package rime

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// FileCopier reuses one buffer across a sequential snapshot or update.
// The zero value is ready to use. Each worker must have its own copier.
type FileCopier struct{ buf []byte }

func (c *FileCopier) Digest(src string) (int64, string, error) {
	return c.transfer(src, nil)
}

func (c *FileCopier) transfer(src string, dst io.Writer) (int64, string, error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	if c.buf == nil {
		c.buf = make([]byte, 64<<10)
	}
	hash := sha256.New()
	var w io.Writer = hash
	if dst != nil {
		w = io.MultiWriter(hash, dst)
	}
	// Hide os.File.WriteTo so CopyBuffer always uses the shared buffer.
	n, err := io.CopyBuffer(w, struct{ io.Reader }{f}, c.buf)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(hash.Sum(nil)), nil
}

// Copy verifies source content before the atomic rename. A blank hash is
// used when creating a new snapshot whose digest is not yet known.
func (c *FileCopier) Copy(src, dst, wantHash string, expected *FileFingerprint) (int64, string, error) {
	var n int64
	var hash string
	err := atomicWrite(dst, 0o644, expected, func(w io.Writer) error {
		var err error
		n, hash, err = c.transfer(src, w)
		if err != nil {
			return err
		}
		if wantHash != "" && hash != wantHash {
			return errors.New("源文件内容已变化，SHA-256 校验失败")
		}
		return nil
	})
	return n, hash, err
}
