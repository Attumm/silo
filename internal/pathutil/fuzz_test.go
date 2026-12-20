package pathutil

import (
	"path/filepath"
	"strings"
	"testing"
)

func FuzzSafeJoinBaseAndCleanFilename(f *testing.F) {
	seeds := [][2]string{
		{"docs/2026", "report.pdf"},
		{"../etc", "passwd"},
		{"..\\windows\\system32", "cmd.exe"},
		{"a/./b", ".."},
		{"", "Vacation (2026) 東京.jpg"},
		{"dir\x00null", "file\x00.txt"},
		{"...", "...hidden..file..mp4"},
	}
	for _, s := range seeds {
		f.Add(s[0], s[1])
	}
	base := f.TempDir()
	absBase, _ := filepath.Abs(base)

	f.Fuzz(func(t *testing.T, dirInput, fileInput string) {
		cleaned := CleanFilename(fileInput)
		if strings.ContainsAny(cleaned, "/\\\x00") || strings.HasPrefix(cleaned, ".") || strings.Contains(cleaned, "..") {
			t.Fatalf("CleanFilename(%q) produced unsafe output %q", fileInput, cleaned)
		}

		for _, cand := range []string{fileInput, cleaned} {
			joined, err := SafeJoinBase(absBase, []string{dirInput}, cand)
			if err != nil {
				continue
			}
			rel, relErr := filepath.Rel(absBase, joined)
			if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				t.Fatalf("SafeJoinBase escaped base! base=%q dir=%q file=%q -> %q", absBase, dirInput, cand, joined)
			}
		}
	})
}
