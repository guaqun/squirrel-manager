package rime

import (
	"bytes"
	"strings"
)

// PatchLine identifies a removed line in the original or an added line in the
// result. Keep the EOL to make changes to the final newline visible.
type PatchLine struct {
	Added  bool
	Number int
	Text   string
}

func (p PreparedPatch) Changes() []PatchLine {
	if bytes.Equal(p.original, p.updated) {
		return nil
	}
	a, b := splitLines(p.original), splitLines(p.updated)
	offset := 0
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		offset++
		a = a[1:]
		b = b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a = a[:len(a)-1]
		b = b[:len(b)-1]
	}
	// Bound the longest-common-subsequence table. Large rewrites are shown
	// as one replacement after stripping the shared prefix and suffix.
	width := len(b) + 1
	var lcs []uint16
	if len(a)+1 <= (1<<20)/width {
		lcs = make([]uint16, (len(a)+1)*width)
		for i := len(a) - 1; i >= 0; i-- {
			for j := len(b) - 1; j >= 0; j-- {
				k := i*width + j
				if a[i] == b[j] {
					lcs[k] = 1 + lcs[k+width+1]
				} else {
					lcs[k] = max(lcs[k+1], lcs[k+width])
				}
			}
		}
	}
	var lines []PatchLine
	for i, j := 0, 0; i < len(a) || j < len(b); {
		k := i*width + j
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i++
			j++
		case j == len(b) || i < len(a) && (lcs == nil || lcs[k+width] >= lcs[k+1]):
			lines = append(lines, PatchLine{false, offset + i + 1, a[i]})
			i++
		default:
			lines = append(lines, PatchLine{true, offset + j + 1, b[j]})
			j++
		}
	}
	return lines
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
