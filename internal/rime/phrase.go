package rime

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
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
	fp, err := ReadFingerprint(path)
	if err != nil {
		return nil, err
	}
	doc := &PhraseDoc{
		Path:        path,
		LineEnding:  "\n",
		Fingerprint: fp,
	}
	if !fp.Exists {
		return doc, nil
	}

	target, err := ResolveWriteTarget(path)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(rawBytes, []byte("\r\n")) {
		doc.LineEnding = "\r\n"
	}

	sc := bufio.NewScanner(bytes.NewReader(rawBytes))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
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
	parts := strings.Split(raw, "\t")
	if len(parts) < 2 {
		return "", "", "", "", false
	}
	word = strings.TrimSpace(parts[0])
	code = strings.TrimSpace(parts[1])
	if len(parts) >= 3 {
		weight = strings.TrimSpace(parts[2])
	}
	if len(parts) >= 4 {
		extra = strings.Join(parts[3:], "\t")
	}
	if word == "" || code == "" {
		return "", "", "", "", false
	}
	return word, code, weight, extra, true
}

// Entries returns all parsed phrase entries with their underlying line indices.
func (d *PhraseDoc) Entries() []PhraseEntry {
	var out []PhraseEntry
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
	d.Lines = append(d.Lines[:lineIdx], d.Lines[lineIdx+1:]...)
	return nil
}

// Format renders the document back to text, keeping untouched lines verbatim and preserving line endings.
func (d *PhraseDoc) Format() string {
	if len(d.Lines) == 0 {
		return ""
	}
	eol := d.LineEnding
	if eol == "" {
		eol = "\n"
	}
	var sb strings.Builder
	for _, l := range d.Lines {
		if l.IsEntry && l.Modified {
			sb.WriteString(formatPhraseEntry(l.Word, l.Code, l.Weight, l.ExtraCols))
		} else {
			sb.WriteString(l.Raw)
		}
		sb.WriteString(eol)
	}
	return sb.String()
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
	content := doc.Format()
	if err := atomicWriteFileChecked(doc.Path, []byte(content), 0o644, expected); err != nil {
		return FileFingerprint{}, err
	}
	fp, err := ReadFingerprint(doc.Path)
	if err == nil {
		doc.Fingerprint = fp
		for i := range doc.Lines {
			if doc.Lines[i].IsEntry && doc.Lines[i].Modified {
				doc.Lines[i].Raw = formatPhraseEntry(doc.Lines[i].Word, doc.Lines[i].Code, doc.Lines[i].Weight, doc.Lines[i].ExtraCols)
				doc.Lines[i].Modified = false
			}
		}
	}
	return fp, err
}

// ParseBatchImport parses pasted text (Tab- or space-separated `word code [weight]` per line).
func ParseBatchImport(text string) ([]PhraseEntry, []string) {
	var entries []PhraseEntry
	var errs []string
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		lineNo := i + 1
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
