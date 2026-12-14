package rime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhraseDocPreservesCommentsBlankLinesAndOrder(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "custom_phrase.txt")
	orig := "# 自定义短语头部注释\n\n# 常用词\n测试短语\tcsdy\t100\n默认权重\tmrqz\n\n# 尾部注释\n"
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := LoadPhraseDoc(p)
	if err != nil {
		t.Fatal(err)
	}
	entries := doc.Entries()
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	if entries[1].Weight != "" {
		t.Errorf("expected empty weight for 默认权重, got %q", entries[1].Weight)
	}

	// Duplicate detection
	if _, err := doc.AddEntry("测试短语", "csdy", "50"); err == nil {
		t.Errorf("expected duplicate error")
	}

	// Invalid code / weight
	if err := ValidatePhrase("词", "BAD_CODE", ""); err == nil {
		t.Errorf("expected uppercase/underscore code to fail")
	}
	if err := ValidatePhrase("词", "ok1", "abc"); err == nil {
		t.Errorf("expected non-integer weight to fail")
	}

	// Edit first entry & add a new entry
	if err := doc.UpdateEntry(entries[0].LineIndex, "测试短语改", "csdy", "200"); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.AddEntry("新增词", "xzc", ""); err != nil {
		t.Fatal(err)
	}

	fp := doc.Fingerprint
	if _, err := SavePhraseDoc(doc, &fp); err != nil {
		t.Fatalf("SavePhraseDoc failed: %v", err)
	}

	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	want := "# 自定义短语头部注释\n\n# 常用词\n测试短语改\tcsdy\t200\n默认权重\tmrqz\n\n# 尾部注释\n新增词\txzc\n"
	if got != want {
		t.Errorf("formatted phrase file mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}

	// External modification detection
	oldFP := doc.Fingerprint
	_ = os.WriteFile(p, []byte("# modified externally\n"), 0o644)
	if _, err := SavePhraseDoc(doc, &oldFP); !errors.Is(err, ErrExternalModified) {
		t.Errorf("expected ErrExternalModified, got %v", err)
	}
}

func TestParseBatchImport(t *testing.T) {
	input := strings.Join([]string{
		"# 注释行应跳过",
		"",
		"你好世界\tnhsj\t100",
		"测试词 csc 50",
		"缺省权重 qsqz",
		"非法编码 BAD!",
		"只有一列",
	}, "\n")

	entries, errs := ParseBatchImport(input)
	if len(entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3 (%+v)", len(entries), entries)
	}
	if len(errs) != 2 {
		t.Fatalf("len(errs) = %d, want 2 (%+v)", len(errs), errs)
	}
	if entries[2].Word != "缺省权重" || entries[2].Code != "qsqz" || entries[2].Weight != "" {
		t.Errorf("unexpected 3rd entry: %+v", entries[2])
	}
}

func TestPhraseDocPreservesExtraColsCRLFAndDoublePinyinCode(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "custom_phrase_double.txt")
	orig := "# CRLF 注释\r\n测试词\ta;b\t100\t第四列备注\r\n"
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := LoadPhraseDoc(p)
	if err != nil {
		t.Fatal(err)
	}
	if doc.LineEnding != "\r\n" {
		t.Fatalf("expected CRLF detection, got %q", doc.LineEnding)
	}
	entries := doc.Entries()
	if err := doc.UpdateEntry(entries[0].LineIndex, "测试词改", "a;b", "200"); err != nil {
		t.Fatalf("double-pinyin code with semicolon should be valid: %v", err)
	}
	fp := doc.Fingerprint
	if _, err := SavePhraseDoc(doc, &fp); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	want := "# CRLF 注释\r\n测试词改\ta;b\t200\t第四列备注\r\n"
	if string(got) != want {
		t.Errorf("extra cols / CRLF not preserved:\ngot:  %q\nwant: %q", string(got), want)
	}
}
