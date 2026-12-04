package deps

import "testing"

func TestParseVersion(t *testing.T) {
	tests := []struct {
		in      string
		want    []int
		wantErr bool
	}{
		{"2026.11.23", []int{2026, 11, 23}, false},
		{"2026.11.23.12345", []int{2026, 11, 23, 12345}, false},
		{" 2026.3.17 ", []int{2026, 3, 17}, false},
		{"2026.11.23+nightly", []int{2026, 11, 23}, false},
		{"2026.11", []int{2026, 11}, false},
		{"", nil, true},
		{"abc", nil, true},
		{"2026..23", nil, true},
	}
	for _, tt := range tests {
		got, err := ParseVersion(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseVersion(%q): err=%v, wantErr=%v", tt.in, err, tt.wantErr)
			continue
		}
		if !tt.wantErr {
			if len(got) != len(tt.want) {
				t.Errorf("ParseVersion(%q) = %v, want %v", tt.in, got, tt.want)
				continue
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("ParseVersion(%q) = %v, want %v", tt.in, got, tt.want)
					break
				}
			}
		}
	}
}

func TestVersionAtLeast(t *testing.T) {
	tests := []struct {
		v, min string
		want   bool
	}{
		{"2026.11.23", "2026.11.23", true},
		{"2026.11.24", "2026.11.23", true},
		{"2026.12.1", "2026.11.23", true},
		{"2027.1.1", "2026.11.23", true},
		{"2026.11.22", "2026.11.23", false},
		{"2026.10.26", "2026.11.23", false},
		{"2026.03.17", "2026.11.23", false},
		{"2026.11.23.99999", "2026.11.23", true}, // nightly суффикс не мешает
		{"2026.11", "2026.11.23", false},         // меньше частей = меньше
		{"garbage", "2026.11.23", false},         // не парсится
		{"2026.11.23", "garbage", false},         // min не парсится
	}
	for _, tt := range tests {
		got := VersionAtLeast(tt.v, tt.min)
		if got != tt.want {
			t.Errorf("VersionAtLeast(%q, %q) = %v, want %v", tt.v, tt.min, got, tt.want)
		}
	}
}

func TestMinYTDLPVersionParses(t *testing.T) {
	if _, err := ParseVersion(MinYTDLPVersion); err != nil {
		t.Fatalf("MinYTDLPVersion %q не парсится: %v", MinYTDLPVersion, err)
	}
}
