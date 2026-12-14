package rime

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrExternalModified is returned when a target file changed on disk since it was loaded.
var ErrExternalModified = errors.New("文件已被外部程序修改")

// ErrSwitchIndexMismatch is returned when a schema's switches list changed order before saving.
var ErrSwitchIndexMismatch = errors.New("方案开关顺序已变化，已取消写入以防错位")

// FileFingerprint tracks a file's existence, mtime, and SHA-256 hash for external modification detection.
type FileFingerprint struct {
	Exists        bool
	MtimeUnixNano int64
	SHA256        string
}

// Equals returns true if two fingerprints represent the same on-disk state.
func (f FileFingerprint) Equals(other FileFingerprint) bool {
	if !f.Exists && !other.Exists {
		return true
	}
	return f.Exists == other.Exists && f.SHA256 == other.SHA256
}

// ResolveWriteTarget resolves symlinks so dotfiles users' symlinked configs write to the real file
// instead of replacing the symlink with a regular file.
func ResolveWriteTarget(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return path, nil
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		realPath, err := filepath.EvalSymlinks(path)
		if err != nil {
			// Broken symlink: follow os.Readlink relative to link dir if possible
			linkDest, rerr := os.Readlink(path)
			if rerr != nil {
				return "", err
			}
			if !filepath.IsAbs(linkDest) {
				linkDest = filepath.Join(filepath.Dir(path), linkDest)
			}
			return filepath.Clean(linkDest), nil
		}
		return realPath, nil
	}
	return path, nil
}

// ReadFingerprint computes the fingerprint of path (following symlinks to the real target).
func ReadFingerprint(path string) (FileFingerprint, error) {
	target, err := ResolveWriteTarget(path)
	if err != nil {
		return FileFingerprint{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return FileFingerprint{Exists: false}, nil
		}
		return FileFingerprint{}, err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return FileFingerprint{}, err
	}
	sum := sha256.Sum256(data)
	return FileFingerprint{
		Exists:        true,
		MtimeUnixNano: info.ModTime().UnixNano(),
		SHA256:        hex.EncodeToString(sum[:]),
	}, nil
}

// AtomicWriteFile writes data atomically to path (resolving symlinks first, preserving permissions).
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	return atomicWriteFileChecked(path, data, perm, nil)
}

func atomicWriteFileChecked(path string, data []byte, perm os.FileMode, expected *FileFingerprint) error {
	target, err := ResolveWriteTarget(path)
	if err != nil {
		return err
	}
	if info, err := os.Stat(target); err == nil {
		perm = info.Mode().Perm()
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".squirrel-mgr-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	// Re-verify fingerprint immediately before rename to narrow TOCTOU window.
	if expected != nil {
		cur, ferr := ReadFingerprint(path)
		if ferr != nil {
			_ = os.Remove(tmpPath)
			return ferr
		}
		if !cur.Equals(*expected) {
			_ = os.Remove(tmpPath)
			return ErrExternalModified
		}
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// PatchOp describes a single set or delete operation on the top-level `patch:` mapping of a *.custom.yaml file.
type PatchOp struct {
	Key    string
	Value  any        // Ignored when Delete is true or Node is non-nil
	Node   *yaml.Node // Optional pre-built YAML node (preserves exact scalar/mapping formatting)
	Delete bool
}

// SetOp creates a PatchOp that sets patch[key] = value.
func SetOp(key string, value any) PatchOp {
	return PatchOp{Key: key, Value: value}
}

// SetNodeOp creates a PatchOp that sets patch[key] = node.
func SetNodeOp(key string, node *yaml.Node) PatchOp {
	return PatchOp{Key: key, Node: node}
}

// DeleteOp creates a PatchOp that removes key from patch.
func DeleteOp(key string) PatchOp {
	return PatchOp{Key: key, Delete: true}
}

// PatchFile is the single unified write channel for all *.custom.yaml edits (Section 5.4):
// external modification check -> yaml.Node tree edit (preserving comments, unknown keys, order) ->
// YAML parse & patch structure validation -> atomic symlink-safe write.
func PatchFile(path string, expected *FileFingerprint, ops []PatchOp) (FileFingerprint, error) {
	if expected != nil {
		cur, err := ReadFingerprint(path)
		if err != nil {
			return FileFingerprint{}, err
		}
		if !cur.Equals(*expected) {
			return cur, ErrExternalModified
		}
	}

	target, err := ResolveWriteTarget(path)
	if err != nil {
		return FileFingerprint{}, err
	}

	var doc yaml.Node
	var preservedLeadingComments string
	raw, rerr := os.ReadFile(target)
	if rerr != nil {
		if !os.IsNotExist(rerr) {
			return FileFingerprint{}, rerr
		}
		doc = newEmptyPatchDoc()
	} else if len(bytes.TrimSpace(raw)) == 0 {
		doc = newEmptyPatchDoc()
	} else {
		// Reject multi-document YAML so we never silently drop document 2+.
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				// Comment-only YAML file: preserve comments as header comments on the new patch doc.
				preservedLeadingComments = strings.TrimRight(string(raw), "\r\n")
				doc = newEmptyPatchDoc()
			} else {
				return FileFingerprint{}, fmt.Errorf("解析原 YAML 失败，已中止写入: %w", err)
			}
		} else {
			var second yaml.Node
			if derr := dec.Decode(&second); derr == nil && len(second.Content) > 0 {
				return FileFingerprint{}, errors.New("检测到多文档 YAML（含多个 --- 分隔块），为避免丢失后续文档已拒绝自动写入")
			}
			if doc.Kind == 0 || len(doc.Content) == 0 {
				preservedLeadingComments = strings.TrimRight(string(raw), "\r\n")
				doc = newEmptyPatchDoc()
			}
		}
	}

	patchMap, err := ensurePatchMapping(&doc)
	if err != nil {
		return FileFingerprint{}, err
	}
	if preservedLeadingComments != "" && len(doc.Content) > 0 && len(doc.Content[0].Content) > 0 {
		doc.Content[0].Content[0].HeadComment = preservedLeadingComments
	}

	for _, op := range ops {
		if op.Delete {
			deleteMappingKey(patchMap, op.Key)
			continue
		}
		var valNode *yaml.Node
		if op.Node != nil {
			valNode = op.Node
		} else {
			valNode, err = toYAMLNode(op.Value)
			if err != nil {
				return FileFingerprint{}, fmt.Errorf("编码配置键 %q 失败: %w", op.Key, err)
			}
		}
		setMappingKey(patchMap, op.Key, valNode)
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		_ = enc.Close()
		return FileFingerprint{}, fmt.Errorf("序列化 YAML 失败: %w", err)
	}
	if err := enc.Close(); err != nil {
		return FileFingerprint{}, err
	}

	outBytes := buf.Bytes()

	// Validate resulting YAML before writing to disk
	var checkDoc yaml.Node
	if err := yaml.Unmarshal(outBytes, &checkDoc); err != nil {
		return FileFingerprint{}, fmt.Errorf("生成的 YAML 校验失败: %w", err)
	}
	if line, msg := validatePatchStructure(&checkDoc); msg != "" {
		return FileFingerprint{}, fmt.Errorf("生成的补丁结构校验失败（第 %d 行）: %s", line, msg)
	}

	if err := atomicWriteFileChecked(path, outBytes, 0o644, expected); err != nil {
		return FileFingerprint{}, err
	}
	return ReadFingerprint(path)
}

func newEmptyPatchDoc() yaml.Node {
	return yaml.Node{
		Kind: yaml.DocumentNode,
		Content: []*yaml.Node{
			{
				Kind: yaml.MappingNode,
				Tag:  "!!map",
				Content: []*yaml.Node{
					{Kind: yaml.ScalarNode, Tag: "!!str", Value: "patch"},
					{Kind: yaml.MappingNode, Tag: "!!map"},
				},
			},
		},
	}
}

func ensurePatchMapping(doc *yaml.Node) (*yaml.Node, error) {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		*doc = newEmptyPatchDoc()
	}
	root := doc.Content[0]
	if root.Kind == 0 || (root.Kind == yaml.ScalarNode && root.Tag == "!!null") {
		root.Kind = yaml.MappingNode
		root.Tag = "!!map"
		root.Value = ""
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("补丁文件顶层不是映射结构，无法写入 patch")
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "patch" {
			val := root.Content[i+1]
			if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
				val.Kind = yaml.MappingNode
				val.Tag = "!!map"
				val.Value = ""
				return val, nil
			}
			if val.Kind != yaml.MappingNode {
				return nil, errors.New("patch 节点不是键值对映射，无法定点修改")
			}
			return val, nil
		}
	}
	patchVal := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "patch"},
		patchVal,
	)
	return patchVal, nil
}

func setMappingKey(m *yaml.Node, key string, val *yaml.Node) {
	// 1. Update flat key in place if it already exists
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			preserveNodeComments(val, m.Content[i+1])
			m.Content[i+1] = val
			return
		}
	}
	// 2. If key is slash-separated and a matching nested path already exists, update it in place
	//    so we never create conflicting flat + nested entries.
	if strings.Contains(key, "/") && setNestedMappingKeyIfExists(m, strings.Split(key, "/"), val) {
		return
	}
	// 3. Append new flat key
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	m.Content = append(m.Content, keyNode, val)
}

func preserveNodeComments(dst, src *yaml.Node) {
	if dst.HeadComment == "" {
		dst.HeadComment = src.HeadComment
	}
	if dst.LineComment == "" {
		dst.LineComment = src.LineComment
	}
	if dst.FootComment == "" {
		dst.FootComment = src.FootComment
	}
}

func setNestedMappingKeyIfExists(m *yaml.Node, parts []string, val *yaml.Node) bool {
	if m == nil || m.Kind != yaml.MappingNode || len(parts) == 0 {
		return false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != parts[0] {
			continue
		}
		if len(parts) == 1 {
			preserveNodeComments(val, m.Content[i+1])
			m.Content[i+1] = val
			return true
		}
		return setNestedMappingKeyIfExists(m.Content[i+1], parts[1:], val)
	}
	return false
}

func deleteMappingKey(m *yaml.Node, key string) {
	// 1. Delete flat key if present
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			break
		}
	}
	// 2. Also delete matching nested path if present (e.g. app_options: {bundle: {ascii_mode: true}})
	if strings.Contains(key, "/") {
		deleteNestedMappingKey(m, strings.Split(key, "/"))
	}
}

func deleteNestedMappingKey(m *yaml.Node, parts []string) bool {
	if m == nil || m.Kind != yaml.MappingNode || len(parts) == 0 {
		return false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != parts[0] {
			continue
		}
		if len(parts) == 1 {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
		deleted := deleteNestedMappingKey(m.Content[i+1], parts[1:])
		// Clean up empty intermediate mapping left behind
		if deleted && m.Content[i+1].Kind == yaml.MappingNode && len(m.Content[i+1].Content) == 0 {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
		}
		return deleted
	}
	return false
}

func toYAMLNode(v any) (*yaml.Node, error) {
	var n yaml.Node
	if err := n.Encode(v); err != nil {
		return nil, err
	}
	return &n, nil
}

// SchemaSwitch represents one toggle switch declared in <schema>.schema.yaml.
type SchemaSwitch struct {
	Index          int
	Name           string
	States         []string
	DefaultReset   int  // -1 if schema does not specify reset
	EffectiveReset int  // 0 or 1 (reflecting custom patch override if present)
	HasOverride    bool // true if <schema>.custom.yaml overrides switches/@<i>/reset
}

// InputSettings holds all editable settings for the Input Settings page (Section 3.3).
type InputSettings struct {
	PageSize           int // 3..10, default 5
	ShiftL             string
	ShiftR             string
	SchemaID           string
	SchemaName         string
	Switches           []SchemaSwitch
	DefaultCustomPath  string
	SchemaCustomPath   string
	DefaultFingerprint FileFingerprint
	SchemaFingerprint  FileFingerprint
}

// ReadInputSettings reads page_size, Shift_L/Shift_R, and dynamic schema switches
// by merging upstream defaults with *.custom.yaml patch overrides.
func ReadInputSettings(rimeDir, schemaID, schemaName string) (InputSettings, error) {
	defCustomPath := filepath.Join(rimeDir, "default.custom.yaml")
	defFP, err := ReadFingerprint(defCustomPath)
	if err != nil {
		return InputSettings{}, err
	}

	res := InputSettings{
		PageSize:           5,
		ShiftL:             "inline_ascii",
		ShiftR:             "commit_code",
		SchemaID:           schemaID,
		SchemaName:         schemaName,
		DefaultCustomPath:  defCustomPath,
		DefaultFingerprint: defFP,
	}

	// 1. Read defaults from default.yaml if present
	if rawDef, err := readYAMLMap(filepath.Join(rimeDir, "default.yaml")); err == nil {
		if v, ok := lookupInt(rawDef, "menu/page_size"); ok && v >= 3 && v <= 10 {
			res.PageSize = v
		}
		if v, ok := lookupString(rawDef, "ascii_composer/switch_key/Shift_L"); ok {
			res.ShiftL = v
		}
		if v, ok := lookupString(rawDef, "ascii_composer/switch_key/Shift_R"); ok {
			res.ShiftR = v
		}
	}

	// 2. Overlay default.custom.yaml patch
	if patchMap, err := readPatchMap(defCustomPath); err == nil && patchMap != nil {
		if v, ok := lookupInt(patchMap, "menu/page_size"); ok && v >= 3 && v <= 10 {
			res.PageSize = v
		}
		if v, ok := lookupString(patchMap, "ascii_composer/switch_key/Shift_L"); ok {
			res.ShiftL = v
		}
		if v, ok := lookupString(patchMap, "ascii_composer/switch_key/Shift_R"); ok {
			res.ShiftR = v
		}
	}

	// 3. Parse switches from <schemaID>.schema.yaml and overlay <schemaID>.custom.yaml
	if schemaID != "" {
		schemaCustomPath := filepath.Join(rimeDir, schemaID+".custom.yaml")
		scFP, err := ReadFingerprint(schemaCustomPath)
		if err != nil {
			return InputSettings{}, err
		}
		res.SchemaCustomPath = schemaCustomPath
		res.SchemaFingerprint = scFP

		switches, _ := parseSchemaSwitches(filepath.Join(rimeDir, schemaID+".schema.yaml"))
		patchMap, _ := readPatchMap(schemaCustomPath)
		for i := range switches {
			key := fmt.Sprintf("switches/@%d/reset", switches[i].Index)
			if v, ok := lookupInt(patchMap, key); ok {
				switches[i].EffectiveReset = clampBinary(v)
				switches[i].HasOverride = true
			}
		}
		res.Switches = switches
	}

	return res, nil
}

// VerifySwitchIndex checks that <schemaID>.schema.yaml still has expectedName at index
// (matching by SchemaSwitch.Index, not filtered slice position) before writing switches/@<index>/reset.
func VerifySwitchIndex(rimeDir, schemaID string, index int, expectedName string) error {
	switches, err := parseSchemaSwitches(filepath.Join(rimeDir, schemaID+".schema.yaml"))
	if err != nil {
		return err
	}
	for _, sw := range switches {
		if sw.Index == index {
			if sw.Name != expectedName {
				return fmt.Errorf("%w: 下标 %d 预期为 %q，实际为 %q", ErrSwitchIndexMismatch, index, expectedName, sw.Name)
			}
			return nil
		}
	}
	return fmt.Errorf("%w: 未找到下标 %d 对应的命名开关", ErrSwitchIndexMismatch, index)
}

func parseSchemaSwitches(schemaPath string) ([]SchemaSwitch, error) {
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Switches []struct {
			Name   string   `yaml:"name"`
			States []string `yaml:"states"`
			Reset  *int     `yaml:"reset"`
		} `yaml:"switches"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]SchemaSwitch, 0, len(raw.Switches))
	for i, sw := range raw.Switches {
		name := strings.TrimSpace(sw.Name)
		if name == "" {
			continue
		}
		defReset := -1
		eff := 0
		if sw.Reset != nil {
			defReset = clampBinary(*sw.Reset)
			eff = defReset
		}
		out = append(out, SchemaSwitch{
			Index:          i,
			Name:           name,
			States:         sw.States,
			DefaultReset:   defReset,
			EffectiveReset: eff,
		})
	}
	return out, nil
}

func clampBinary(v int) int {
	if v != 0 {
		return 1
	}
	return 0
}

func readYAMLMap(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func readPatchMap(path string) (map[string]any, error) {
	m, err := readYAMLMap(path)
	if err != nil || m == nil {
		return nil, err
	}
	p, ok := m["patch"].(map[string]any)
	if !ok {
		return nil, nil
	}
	return p, nil
}

// lookupAny checks flat slash-path key ("a/b/c") first, then nested maps (m["a"]["b"]["c"]).
func lookupAny(m map[string]any, slashKey string) (any, bool) {
	if m == nil {
		return nil, false
	}
	if v, ok := m[slashKey]; ok {
		return v, true
	}
	parts := strings.Split(slashKey, "/")
	var cur any = m
	for _, p := range parts {
		cm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := cm[p]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func lookupInt(m map[string]any, slashKey string) (int, bool) {
	v, ok := lookupAny(m, slashKey)
	if !ok {
		return 0, false
	}
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

func lookupString(m map[string]any, slashKey string) (string, bool) {
	v, ok := lookupAny(m, slashKey)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(s), true
}

func lookupBool(m map[string]any, slashKey string) (bool, bool) {
	v, ok := lookupAny(m, slashKey)
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

// SaveSchemaList writes patch.schema_list to default.custom.yaml via PatchFile.
// Refuses empty schema list (Section 3.2: at least one schema must remain enabled).
func SaveSchemaList(defaultCustomPath string, expected *FileFingerprint, schemaIDs []string) (FileFingerprint, error) {
	var cleaned []string
	seen := map[string]struct{}{}
	for _, id := range schemaIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return FileFingerprint{}, errors.New("至少需要保留一个已启用的输入方案")
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, id := range cleaned {
		seq.Content = append(seq.Content, &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "schema"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: id},
			},
		})
	}
	return PatchFile(defaultCustomPath, expected, []PatchOp{
		SetNodeOp("schema_list", seq),
	})
}
