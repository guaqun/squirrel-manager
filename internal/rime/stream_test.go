package rime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSquirrelLogTailAcrossBlocks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rime.Squirrel.INFO")
	long := strings.Repeat("词", 5000)
	for _, data := range []string{"", "\n\n", "a\nb", "a\nb\nc\n\n", "x\n\n/home/user/" + long + "\nend" + strings.Repeat("\n", 9000), "line\n" + strings.Repeat("a", 8192)} {
		writeFixtureFile(t, path, data)
		lines := strings.Split(strings.TrimRight(data, "\n"), "\n")
		want := strings.ReplaceAll(strings.Join(lines[max(0, len(lines)-2):], "\n"), "/home/user", "~")
		got, name, err := ReadSquirrelLogTail(dir, "/home/user", 2)
		if err != nil || name != path || got != want {
			t.Fatalf("got %d bytes, expected %d, err %v", len(got), len(want), err)
		}
	}
}

func TestFileCopierRejectsChangesBeforeRename(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "destination")
	writeFixtureFile(t, src, strings.Repeat("data", 50000))
	writeFixtureFile(t, dst, "old")
	var copier FileCopier
	size, digest, err := copier.Digest(src)
	if err != nil || size != 200000 {
		t.Fatalf("digest: %d %v", size, err)
	}
	if _, _, err := copier.Copy(src, dst, "invalid", nil); err == nil {
		t.Fatal("bad source accepted")
	}
	if _, _, err := copier.Copy(src, dst, digest, &FileFingerprint{}); !errors.Is(err, ErrExternalModified) {
		t.Fatalf("modified destination accepted: %v", err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "old" {
		t.Fatal("destination was overwritten")
	}
	if n, hash, err := copier.Copy(src, dst, digest, nil); err != nil || hash != digest || n != size {
		t.Fatalf("copy: %d %q %v", n, hash, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatal("temporary file leaked")
	}
}

func TestAppendBatchDeduplicatesInOrder(t *testing.T) {
	doc := &PhraseDoc{LineEnding: "\r\n", Lines: []PhraseLine{{Raw: "# comment"}}}
	if _, err := doc.AddEntry("你好", "nh", "5"); err != nil {
		t.Fatal(err)
	}
	entries, errs := ParseBatchImport("你好 nh 7\n谢谢 xx 8\n谢谢 xx 1\n你好 nihao")
	if len(errs) > 0 || doc.AppendBatch(entries) != 2 || doc.Format() != "# comment\r\n你好\tnh\t5\r\n谢谢\txx\t8\r\n你好\tnihao\r\n" {
		t.Fatalf("unexpected batch %q %v", doc.Format(), errs)
	}
}
