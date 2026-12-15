package rime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// PhraseLine represents one line in custom_phrase*.txt.
// Comment and blank lines preserve Raw verbatim; entry lines parse Word, Code, Weight, and any ExtraCols (4th+ tab columns).
type PhraseLine struct {
	Raw       string
	IsEntry   bool
	Modified  bool
	Word      string
	Code      string
	Weight    string
	ExtraCols string
}

// PhraseEntry is a parsed user-facing custom phrase entry.
type PhraseEntry struct {
	LineIndex int
	Word      string
	Code      string
	Weight    string
}

// PhraseDoc holds the full line-preserving representation of custom_phrase*.txt.
type PhraseDoc struct {
	Path        string
	Lines       []PhraseLine
	LineEnding  string // "\n" or "\r\n" preserved from source file
	Fingerprint FileFingerprint
}

var validPhraseCodeRe = regexp.MustCompile(`^[a-z0-9;,'./-]+$`)

// ValidatePhrase checks a custom phrase entry according to Section 3.4 rules.
func ValidatePhrase(word, code, weight string) error {
	word = strings.TrimSpace(word)
	code = strings.TrimSpace(code)
	weight = strings.TrimSpace(weight)
	if word == "" {
		return errors.New("词条内容不能为空")
	}
	if strings.ContainsAny(word, "\t\r\n") {
		return errors.New("词条内容不能包含制表符或换行符")
	}
	if code == "" {
		return errors.New("编码不能为空")
	}
	if !validPhraseCodeRe.MatchString(code) {
		return errors.New("编码只允许小写字母、数字及双拼常用符号（例如 tnxl）")
	}
	if weight != "" {
		if _, err := strconv.Atoi(weight); err != nil {
			return errors.New("权重必须是整数（可留空）")
		}
	}
	return nil
}

// LoadPhraseDoc reads custom_phrase*.txt while preserving all comments, blank lines, and line order.
func LoadPhraseDoc(path string) (*PhraseDoc, error) {
	return LoadPhraseDocContext(context.Background(), path)
}

func LoadPhraseDocContext(ctx context.Context, path string) (*PhraseDoc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc := &PhraseDoc{Path: path, LineEnding: "\n"}
	target, err := ResolveWriteTarget(path)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return doc, nil
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Fingerprint exactly the bytes being edited, without reading the file twice.
	doc.Fingerprint = FileFingerprint{Exists: true, SHA256: fmt.Sprintf("%x", sha256.Sum256(rawBytes))}
	doc.Lines = make([]PhraseLine, 0, bytes.Count(rawBytes, []byte("\n"))+1)
	if bytes.Contains(rawBytes, []byte("\r\n")) {
		doc.LineEnding = "\r\n"
	}

	sc := bufio.NewScanner(bytes.NewReader(rawBytes))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		if len(doc.Lines)%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		raw := strings.TrimRight(sc.Text(), "\r")
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			doc.Lines = append(doc.Lines, PhraseLine{Raw: raw})
			continue
		}
		word, code, weight, extra, ok := parsePhraseLine(raw)
		if !ok {
			doc.Lines = append(doc.Lines, PhraseLine{Raw: raw})
			continue
		}
		doc.Lines = append(doc.Lines, PhraseLine{
			Raw:       raw,
			IsEntry:   true,
			Word:      word,
			Code:      code,
			Weight:    weight,
			ExtraCols: extra,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return doc, nil
}

func parsePhraseLine(raw string) (word, code, weight, extra string, ok bool) {
	word, rest, ok := strings.Cut(raw, "\t")
	if !ok {
		return "", "", "", "", false
	}
	code, rest, _ = strings.Cut(rest, "\t")
	weight, extra, _ = strings.Cut(rest, "\t")
	word, code, weight = strings.TrimSpace(word), strings.TrimSpace(code), strings.TrimSpace(weight)
	if word == "" || code == "" {
		return "", "", "", "", false
	}
	return word, code, weight, extra, true
}

// Entries returns all parsed phrase entries with their underlying line indices.
func (d *PhraseDoc) Entries() []PhraseEntry {
	out := make([]PhraseEntry, 0, len(d.Lines))
	for i, l := range d.Lines {
		if l.IsEntry {
			out = append(out, PhraseEntry{
				LineIndex: i,
				Word:      l.Word,
				Code:      l.Code,
				Weight:    l.Weight,
			})
		}
	}
	return out
}

// FindDuplicate returns the line index of an existing entry with identical word & code,
// excluding excludeLineIdx (pass -1 when adding a new entry). Returns -1 if not found.
func (d *PhraseDoc) FindDuplicate(word, code string, excludeLineIdx int) int {
	w := strings.TrimSpace(word)
	c := strings.TrimSpace(code)
	for i, l := range d.Lines {
		if !l.IsEntry || i == excludeLineIdx {
			continue
		}
		if l.Word == w && l.Code == c {
			return i
		}
	}
	return -1
}

// AddEntry appends a validated, non-duplicate entry to the document.
func (d *PhraseDoc) AddEntry(word, code, weight string) (int, error) {
	word = strings.TrimSpace(word)
	code = strings.TrimSpace(code)
	weight = strings.TrimSpace(weight)
	if err := ValidatePhrase(word, code, weight); err != nil {
		return -1, err
	}
	if dup := d.FindDuplicate(word, code, -1); dup >= 0 {
		return dup, fmt.Errorf("已存在相同短语（%s / %s）", word, code)
	}
	d.Lines = append(d.Lines, PhraseLine{
		IsEntry:  true,
		Modified: true,
		Word:     word,
		Code:     code,
		Weight:   weight,
	})
	return len(d.Lines) - 1, nil
}

// AppendBatch imports validated ParseBatchImport results, checking the existing
// document and earlier rows of the batch in one pass.
func (d *PhraseDoc) AppendBatch(entries []PhraseEntry) int {
	if len(entries) == 0 {
		return 0
	}
	type key struct{ word, code string }
	// Index only incoming keys, even for a small paste into a large dictionary.
	pending := make(map[key]bool, len(entries))
	for _, e := range entries {
		pending[key{e.Word, e.Code}] = true
	}
	for _, l := range d.Lines {
		if l.IsEntry {
			delete(pending, key{l.Word, l.Code})
		}
	}
	oldLen := len(d.Lines)
	for _, e := range entries {
		k := key{e.Word, e.Code}
		if !pending[k] {
			continue
		}
		delete(pending, k)
		d.Lines = append(d.Lines, PhraseLine{IsEntry: true, Modified: true, Word: e.Word, Code: e.Code, Weight: e.Weight})
	}
	return len(d.Lines) - oldLen
}

// UpdateEntry edits an existing entry in place without disturbing surrounding comments or order.
func (d *PhraseDoc) UpdateEntry(lineIdx int, word, code, weight string) error {
	if lineIdx < 0 || lineIdx >= len(d.Lines) || !d.Lines[lineIdx].IsEntry {
		return errors.New("目标短语行不存在")
	}
	word = strings.TrimSpace(word)
	code = strings.TrimSpace(code)
	weight = strings.TrimSpace(weight)
	if err := ValidatePhrase(word, code, weight); err != nil {
		return err
	}
	if dup := d.FindDuplicate(word, code, lineIdx); dup >= 0 {
		return fmt.Errorf("已存在相同短语（%s / %s）", word, code)
	}
	d.Lines[lineIdx].Word = word
	d.Lines[lineIdx].Code = code
	d.Lines[lineIdx].Weight = weight
	d.Lines[lineIdx].Modified = true
	return nil
}

// DeleteEntry removes a single entry line while leaving all other lines untouched.
func (d *PhraseDoc) DeleteEntry(lineIdx int) error {
	if lineIdx < 0 || lineIdx >= len(d.Lines) || !d.Lines[lineIdx].IsEntry {
		return errors.New("目标短语行不存在")
	}
	d.Lines = slices.Delete(d.Lines, lineIdx, lineIdx+1)
	return nil
}

// Format renders the document back to text, keeping untouched lines verbatim and preserving line endings.
func (d *PhraseDoc) Format() string {
	if len(d.Lines) == 0 {
		return ""
	}
	size := len(d.Lines) * len(d.LineEnding)
	for i := range d.Lines {
		size += len(d.Lines[i].Raw)
	}
	var sb strings.Builder
	sb.Grow(size)
	_ = d.writeTo(&sb)
	return sb.String()
}

func (d *PhraseDoc) writeTo(w io.StringWriter) error {
	eol := d.LineEnding
	if eol == "" {
		eol = "\n"
	}
	for _, l := range d.Lines {
		raw := l.Raw
		if l.IsEntry && l.Modified {
			raw = formatPhraseEntry(l.Word, l.Code, l.Weight, l.ExtraCols)
		}
		if _, err := w.WriteString(raw); err != nil {
			return err
		}
		if _, err := w.WriteString(eol); err != nil {
			return err
		}
	}
	return nil
}

func formatPhraseEntry(word, code, weight, extra string) string {
	if extra != "" {
		return word + "\t" + code + "\t" + weight + "\t" + extra
	}
	if weight != "" {
		return word + "\t" + code + "\t" + weight
	}
	return word + "\t" + code
}

// SavePhraseDoc writes PhraseDoc atomically with external modification checking.
func SavePhraseDoc(doc *PhraseDoc, expected *FileFingerprint) (FileFingerprint, error) {
	if expected != nil {
		cur, err := ReadFingerprint(doc.Path)
		if err != nil {
			return FileFingerprint{}, err
		}
		if !cur.Equals(*expected) {
			return cur, ErrExternalModified
		}
	}
	// Compute the fingerprint of the exact bytes sent to the temporary file.
	hash := sha256.New()
	err := atomicWrite(doc.Path, 0o644, expected, func(w io.Writer) error {
		buf := bufio.NewWriterSize(io.MultiWriter(w, hash), 64<<10)
		if err := doc.writeTo(buf); err != nil {
			return err
		}
		return buf.Flush()
	})
	if err != nil {
		return FileFingerprint{}, err
	}
	doc.Fingerprint = FileFingerprint{Exists: true, SHA256: fmt.Sprintf("%x", hash.Sum(nil))}
	if info, err := os.Stat(doc.Path); err == nil {
		doc.Fingerprint.MtimeUnixNano = info.ModTime().UnixNano()
	}
	for i := range doc.Lines {
		l := &doc.Lines[i]
		if l.IsEntry && l.Modified {
			l.Raw = formatPhraseEntry(l.Word, l.Code, l.Weight, l.ExtraCols)
			l.Modified = false
		}
	}
	return doc.Fingerprint, nil
}

// ParseBatchImport parses pasted text (Tab- or space-separated `word code [weight]` per line).
func ParseBatchImport(text string) ([]PhraseEntry, []string) {
	var entries []PhraseEntry
	var errs []string
	lineNo := 0
	for raw := range strings.Lines(text) {
		lineNo++
		trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		var parts []string
		if strings.Contains(trimmed, "\t") {
			for _, p := range strings.Split(trimmed, "\t") {
				parts = append(parts, strings.TrimSpace(p))
			}
		} else {
			parts = strings.Fields(trimmed)
		}
		if len(parts) < 2 {
			errs = append(errs, fmt.Sprintf("第 %d 行格式无效（需要「词 编码 [权重]」）", lineNo))
			continue
		}
		word := parts[0]
		code := parts[1]
		weight := ""
		if len(parts) >= 3 {
			weight = parts[2]
		}
		if err := ValidatePhrase(word, code, weight); err != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：%v", lineNo, err))
			continue
		}
		entries = append(entries, PhraseEntry{
			Word:   word,
			Code:   code,
			Weight: weight,
		})
	}
	return entries, errs
}
