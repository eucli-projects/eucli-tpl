package model

import "testing"

func TestNormalizeDestPathGuards(t *testing.T) {
	valid := []struct {
		raw      string
		allowDot bool
		want     string
	}{
		{"README.md", false, "README.md"},
		{`docs\guide\usage.md`, false, "docs/guide/usage.md"},
		{".gitattributes", false, ".gitattributes"},
		{"", true, "."},
		{".", true, "."},
		{"./sub/dir/", true, "sub/dir"},
	}
	for _, tc := range valid {
		got, err := NormalizeDestPath(tc.raw, tc.allowDot)
		if err != nil {
			t.Fatalf("expected valid path %q, got err: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeDestPath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	invalid := []struct {
		raw      string
		allowDot bool
	}{
		{"", false},
		{".", false},
		{"../escape.txt", false},
		{"a/../../escape.txt", true},
		{"/etc/passwd", false},
		{`\windows\system32`, true},
		{`C:\temp\a.txt`, false},
		{"CON", false},
		{"docs/NUL.txt", false},
		{"bad*name.txt", false},
	}
	for _, tc := range invalid {
		if got, err := NormalizeDestPath(tc.raw, tc.allowDot); err == nil {
			t.Fatalf("expected error for invalid dest %q, got %q", tc.raw, got)
		}
	}
}
