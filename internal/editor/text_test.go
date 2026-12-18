package editor

import "testing"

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
