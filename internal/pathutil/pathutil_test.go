package pathutil

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRemoveEmpty(t *testing.T) {
	testcases := []struct {
		input    []string
		expected []string
	}{
		{[]string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{[]string{"", "b", "c"}, []string{"b", "c"}},
		{[]string{"", "", "c"}, []string{"c"}},
		{[]string{"", "", ""}, []string{}},
		{[]string{"abc", "", ""}, []string{"abc"}},
		{[]string{"abc", "def", ""}, []string{"abc", "def"}},
		{[]string{"abc", "def", "ghi"}, []string{"abc", "def", "ghi"}},
	}

	for tcNumber, testcase := range testcases {
		result := RemoveEmpty(testcase.input)
		if !reflect.DeepEqual(result, testcase.expected) {
			t.Error("testcase", tcNumber, "expected", testcase.expected, "!=", result)
		}
	}
}

func TestStripTrailingSlash(t *testing.T) {
	testcases := []struct {
		input    string
		expected string
	}{
		{"", ""},
		{"/", ""},
		{"//", "/"},
		{"a/b/c", "a/b/c"},
		{"a/b/c/", "a/b/c"},
		{"/a/b/c", "/a/b/c"},
	}

	for tcNumber, testcase := range testcases {
		result := StripTrailingSlash(testcase.input)
		if result != testcase.expected {
			t.Error("testcase", tcNumber, "expected", testcase.expected, "!=", result)
		}
	}
}

func TestSafeJoinBase(t *testing.T) {
	base := t.TempDir()

	got, err := SafeJoinBase(base, []string{"sub", "nested"}, "hello.txt")
	if err != nil {
		t.Fatalf("expected valid path, got err: %v", err)
	}
	want := filepath.Join(base, "sub", "nested", "hello.txt")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	badCases := []struct {
		dirs []string
		file string
	}{
		{[]string{".."}, "escape.txt"},
		{[]string{"a/../../etc"}, "passwd"},
		{nil, "../escape.txt"},
		{nil, ""},
		{nil, ".."},
	}
	for _, tc := range badCases {
		if _, err := SafeJoinBase(base, tc.dirs, tc.file); err == nil {
			t.Errorf("expected error for dirs=%v file=%q, got nil", tc.dirs, tc.file)
		}
	}
}
