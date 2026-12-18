package editor

import (
	"strings"
	"testing"
)

func TestLineWidth(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"abc", 3},
		{"a\tb", 5},    // tab jumps to column 4
		{"abcd\tb", 9}, // a full tab after 4 characters
		{"șțăî", 4},
		{"世界", 4},
		{"x\r", 3}, // \r shows as ^M
		{"é", 1},
	}
	for _, c := range cases {
		if got := lineWidth(c.in, 4); got != c.want {
			t.Errorf("lineWidth(%q) = %d, want %d", c.in, got, c.want)
		}
		if got := len(layoutLine(c.in, 4)); got != c.want {
			t.Errorf("len(layoutLine(%q)) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestLayoutLineOffsets(t *testing.T) {
	cells := layoutLine("a世\tb", 4)
	// a | 世 世 | tab (one column: 3 -> 4) | b
	wantOff := []int{0, 1, 1, 4, 5}
	if len(cells) != len(wantOff) {
		t.Fatalf("got %d cells, want %d", len(cells), len(wantOff))
	}
	for i, c := range cells {
		if c.off != wantOff[i] {
			t.Errorf("cell %d off = %d, want %d", i, c.off, wantOff[i])
		}
	}
	if cells[2].r != 0 {
		t.Errorf("second column of a wide character should be empty")
	}
}

func TestDropLastRune(t *testing.T) {
	if got := dropLastRune("aș"); got != "a" {
		t.Fatalf("got %q", got)
	}
	if got := dropLastRune(""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestWrapLine(t *testing.T) {
	rowsOf := func(line string, width int) []string {
		cells := layoutLine(line, 4)
		var out []string
		for _, r := range wrapLine(cells, width) {
			s := strings.Repeat(" ", r.indent)
			for _, c := range cells[r.start:r.end] {
				if c.r != 0 {
					s += string(c.r)
				}
			}
			out = append(out, s)
		}
		return out
	}
	cases := []struct {
		line  string
		width int
		want  []string
	}{
		{"short", 10, []string{"short"}},
		{"one two three", 8, []string{"one two ", "three"}},
		{"  ab cd ef gh", 7, []string{"  ab cd", "  ef gh"}},
		{"  ab cde fg", 7, []string{"  ab ", "  cde ", "  fg"}},
		{"abcdefghij", 4, []string{"abcd", "efgh", "ij"}},                              // no space: hard cut
		{"        deep indent here", 10, []string{"        de", "ep indent ", "here"}}, // indent too wide: none
		{"a世界b", 3, []string{"a世", "界b"}},
		{"ab世c", 3, []string{"ab", "世c"}}, // a wide character is never split
	}
	for _, c := range cases {
		got := rowsOf(c.line, c.width)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("wrap(%q, %d) = %q, want %q", c.line, c.width, got, c.want)
		}
	}
}

func TestFuzzyMatchPrefersFileNames(t *testing.T) {
	a, _, okA := fuzzyMatch("srv", "server.go")
	b, _, okB := fuzzyMatch("srv", "internal/observer.go")
	c, _, okC := fuzzyMatch("srv", "cmd/serve/main.go")
	if !okA || !okB || !okC {
		t.Fatal("expected all to match")
	}
	if !(a > b) || !(a > c) {
		t.Fatalf("server.go %d should beat observer.go %d and serve/main.go %d", a, b, c)
	}
	if _, _, ok := fuzzyMatch("xyz", "server.go"); ok {
		t.Fatal("xyz matched server.go")
	}
}

func TestPasswordStrength(t *testing.T) {
	for _, c := range []struct{ pw, want string }{
		{"abc", "too short"},
		{"aaaaaaaaaa", "weak"},
		{"river-copper-falcon-82", "strong"},
	} {
		if _, got := passwordStrength([]byte(c.pw)); got != c.want {
			t.Errorf("strength(%q) = %q, want %q", c.pw, got, c.want)
		}
	}
}

func TestTruncateMiddle(t *testing.T) {
	cases := []struct {
		in   string
		w    int
		want string
	}{
		{"short.py", 10, "short.py"},
		{"antoniu_tema_13_varianta_finala.py", 16, "antoniu_…nala.py"},
		{"antoniu_temaa_13.py", 12, "antoni…13.py"},
		{"node_modules", 8, "node…les"},
	}
	for _, c := range cases {
		got := truncateMiddle(c.in, c.w)
		if got != c.want || textWidth(got) > c.w {
			t.Errorf("truncateMiddle(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
	}
}
