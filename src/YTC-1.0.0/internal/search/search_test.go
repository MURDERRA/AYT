package search

import "testing"

func TestIsBotCheckError(t *testing.T) {
	tests := []struct {
		stderr string
		want   bool
	}{
		{"ERROR: [youtube] dQw4w9WgXcQ: The page needs to be reloaded.", true},
		{"ERROR: Sign in to confirm you're not a bot", true},
		{"Sign in to confirm you're not a bot. See https://...", true},
		{"ERROR: [youtube] xyz: Requested format is not available.", false},
		{"ERROR: [youtube] xyz: Video unavailable.", false},
		{"", false},
		{"WARNING: something else\nERROR: [youtube] abc: HTTP Error 403", false},
	}
	for _, tt := range tests {
		if got := IsBotCheckError(tt.stderr); got != tt.want {
			t.Errorf("IsBotCheckError(%q) = %v, want %v", tt.stderr, got, tt.want)
		}
	}
}

func TestFirstLine(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"\n\n  \n", ""},
		{"hello", "hello"},
		{"\nERROR: something\nmore", "ERROR: something"},
		{longLine(300), longLine(200) + "…"},
	}
	for _, tt := range tests {
		if got := firstLine(tt.in); got != tt.want {
			t.Errorf("firstLine(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func longLine(n int) string {
	s := make([]byte, n)
	for i := range s {
		s[i] = 'a'
	}
	return string(s)
}
