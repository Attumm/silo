package pathutil

import (
	"crypto/subtle"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

var ErrInvalidPath = errors.New("invalid path")

// SafeJoinBase joins base, optional subdirectories, and filename while guaranteeing
// the resulting path stays strictly inside base.
func SafeJoinBase(base string, dirs []string, filename string) (string, error) {
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\\x00") {
		return "", ErrInvalidPath
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	parts := []string{absBase}
	for _, d := range dirs {
		if strings.ContainsRune(d, '\x00') {
			return "", ErrInvalidPath
		}
		for _, seg := range strings.FieldsFunc(d, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == "" || seg == "." || seg == ".." {
				return "", ErrInvalidPath
			}
			parts = append(parts, seg)
		}
	}
	parts = append(parts, filename)
	target := filepath.Clean(filepath.Join(parts...))

	rel, err := filepath.Rel(absBase, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return target, nil
}

// CleanFilename sanitizes an uploaded filename while preserving Unicode letters/digits,
// spaces, parentheses, brackets, plus, and safe punctuation, and collapsing consecutive dots.
func CleanFilename(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.LastIndexAny(s, "/\\"); idx >= 0 {
		s = s[idx+1:]
	}
	var n []rune
	prevDot := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			prevDot = false
			n = append(n, r)
		case r == '-' || r == '_' || r == ' ' || r == '(' || r == ')' || r == '[' || r == ']' || r == '+' || r == '\'' || r == ',' || r == '@':
			prevDot = false
			n = append(n, r)
		case r == '.' && !prevDot:
			prevDot = true
			n = append(n, r)
		}
	}
	out := strings.Trim(string(n), " ")
	out = strings.TrimLeft(out, ".")
	return out
}

// RemoveEmpty returns a slice containing only non-empty strings.
func RemoveEmpty(l []string) []string {
	nonEmpty := []string{}
	for _, v := range l {
		if len(v) > 0 {
			nonEmpty = append(nonEmpty, v)
		}
	}
	return nonEmpty
}

// FilenameFromAbsPath strips directory components and returns the basename.
func FilenameFromAbsPath(absPath string) string {
	items := strings.Split(absPath, string(filepath.Separator))
	return items[len(items)-1]
}

// IntMoreDefault parses an integer >= defaultN, or returns defaultN on error.
func IntMoreDefault(s string, defaultN int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < defaultN {
		return defaultN
	}
	return n
}

// BasePathParser normalizes base directory path inputs.
func BasePathParser(s string) string {
	if len(s) == 1 {
		return s
	}
	return StripTrailingSlash(s)
}

// StripTrailingSlash strips a single trailing '/' if present.
func StripTrailingSlash(s string) string {
	if len(s) == 0 {
		return s
	}
	if s[len(s)-1] == '/' {
		return s[:len(s)-1]
	}
	return s
}

// SecretEqual compares a client-supplied credential in constant time.
func SecretEqual(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// ToSlashPath normalizes Windows backslashes to forward slashes.
func ToSlashPath(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}
