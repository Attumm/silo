package main

// utils

import (
	"crypto/subtle"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

var errInvalidPath = errors.New("invalid path")

// safeJoinBase joins base, optional subdirectories, and filename while guaranteeing
// the resulting path stays strictly inside base.
func safeJoinBase(base string, dirs []string, filename string) (string, error) {
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\\x00") {
		return "", errInvalidPath
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	parts := []string{absBase}
	for _, d := range dirs {
		if strings.ContainsRune(d, '\x00') {
			return "", errInvalidPath
		}
		for _, seg := range strings.FieldsFunc(d, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == "" || seg == "." || seg == ".." {
				return "", errInvalidPath
			}
			parts = append(parts, seg)
		}
	}
	parts = append(parts, filename)
	target := filepath.Clean(filepath.Join(parts...))

	rel, err := filepath.Rel(absBase, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errInvalidPath
	}
	return target, nil
}

// cleanFilename sanitizes an uploaded filename while preserving Unicode letters/digits,
// spaces, parentheses, brackets, plus, and safe punctuation, and collapsing consecutive dots.
func cleanFilename(s string) string {
	s = strings.TrimSpace(s)
	// Strip any client-supplied directory prefix (e.g. Windows C:\foo\bar.txt or /foo/bar.txt)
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

// Util Functions

// Return slice with strings that are not empty
func removeEmpty(l []string) []string {
	nonEmpty := []string{}
	for _, v := range l {
		if len(v) > 0 {
			nonEmpty = append(nonEmpty, v)
		}
	}
	return nonEmpty
}

// Remove the path, and return the filename
func FilenameFromAbsPath(absPath string) string {
	items := strings.Split(absPath, string(filepath.Separator))
	return items[len(items)-1]
}

// Parse int from string
// if parsed int or error return default value
func intMoreDefault(s string, defaultN int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < defaultN {
		return defaultN
	}
	return n
}

// Parses input for basepath
func BasePathParser(s string) string {
	if len(s) == 1 {
		return s
	}
	return stripTrailingSlash(s)
}

// strips Tralling Slash from string
func stripTrailingSlash(s string) string {
	if len(s) == 0 {
		return s
	}
	if s[len(s)-1] == '/' {
		return s[:len(s)-1]
	}
	return s
}

// secretEqual compares a client-supplied credential in constant time.
func secretEqual(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
