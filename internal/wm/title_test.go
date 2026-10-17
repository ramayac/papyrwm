package wm

import (
	"strings"
	"testing"
)

func TestTitleFallback(t *testing.T) {
	for _, tc := range []struct{ utf, legacy, class, want string }{
		{"UTF name", "old", "Class", "UTF name"}, {"", "old", "Class", "old"}, {"\x00\n", "", "Class", "Class"}, {"", "", "", "Window 0x2a"},
	} {
		if got := titleFromProperties(tc.utf, tc.legacy, tc.class, 42); got != tc.want {
			t.Fatalf("got %q want %q", got, tc.want)
		}
	}
}
func TestTitleNormalizationAndFit(t *testing.T) {
	if got := normalizeTitle("a\nb\x00\t界é"); got != "ab??" {
		t.Fatalf("normalize %q", got)
	}
	if len(normalizeTitle(strings.Repeat("a", 5000))) != 4096 {
		t.Fatal("unbounded title")
	}
	var widths [256]int
	for i := range widths {
		widths[i] = 6
	}
	for _, tc := range []struct {
		s    string
		w    int
		want string
	}{{"hello", 30, "hello"}, {"hello", 24, "h..."}, {"hello", 17, ""}, {"", 0, ""}, {"abc", 0, ""}} {
		if got := fitTitle(tc.s, tc.w, widths); got != tc.want {
			t.Fatalf("fit %q %d => %q want %q", tc.s, tc.w, got, tc.want)
		}
	}
	if got := fitTitle(strings.Repeat("a", 1000), 10000, widths); len(got) != 255 || !strings.HasSuffix(got, "...") {
		t.Fatal("X request title bound")
	}
}
