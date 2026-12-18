package editor

import (
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// cell is one terminal column of a displayed line.
type cell struct {
	r    rune   // rune to draw; 0 for the second column of a wide character
	comb []rune // combining marks drawn with r
	off  int    // byte offset in the line of the character this column shows
	ctrl bool   // part of a control character shown as ^X
}

// runeCells returns how many columns r takes when it starts at column col.
func runeCells(r rune, col, tabWidth int) int {
	switch {
	case r >= 0x20 && r < 0x7f:
		return 1 // plain ASCII: the common case, kept fast
	case r == '\t':
		return tabWidth - col%tabWidth
	case r < 0x20 || r == 0x7f:
		return 2 // shown as ^X
	}
	w := runewidth.RuneWidth(r)
	if w == 0 && col == 0 {
		return 1 // a combining mark with nothing to attach to
	}
	return w
}

func normTab(tabWidth int) int {
	if tabWidth < 1 {
		return 4
	}
	return tabWidth
}

// lineWidth returns how many columns s takes on screen.
func lineWidth(s string, tabWidth int) int {
	tabWidth = normTab(tabWidth)
	w := 0
	for _, r := range s {
		w += runeCells(r, w, tabWidth)
	}
	return w
}

// layoutLine splits a line into screen columns. Tabs jump to the next tab
// stop, wide characters take two columns and control characters show as ^X.
func layoutLine(line string, tabWidth int) []cell {
	tabWidth = normTab(tabWidth)
	cells := make([]cell, 0, len(line))
	for i, r := range line {
		n := runeCells(r, len(cells), tabWidth)
		switch {
		case r == '\t':
			for k := 0; k < n; k++ {
				cells = append(cells, cell{r: ' ', off: i})
			}
		case r < 0x20 || r == 0x7f:
			shown := r + '@'
			if r == 0x7f {
				shown = '?'
			}
			cells = append(cells, cell{r: '^', off: i, ctrl: true}, cell{r: shown, off: i, ctrl: true})
		case n == 0:
			k := len(cells) - 1
			if cells[k].r == 0 && k > 0 {
				k--
			}
			cells[k].comb = append(cells[k].comb, r)
		case n == 2:
			cells = append(cells, cell{r: r, off: i}, cell{r: 0, off: i})
		default:
			cells = append(cells, cell{r: r, off: i})
		}
	}
	return cells
}

// visualRows returns the number of screen rows a line of visualWidth columns
// occupies when the content area is contentWidth columns wide.
func visualRows(visualWidth, contentWidth int) int {
	if contentWidth <= 0 || visualWidth == 0 {
		return 1
	}
	return (visualWidth + contentWidth - 1) / contentWidth
}

// drawText draws s from column x, stopping before column maxX, and returns
// the column after the last one drawn. Wide characters take two columns.
func drawText(s tcell.Screen, x, y, maxX int, text string, st tcell.Style) int {
	for _, r := range text {
		w := runewidth.RuneWidth(r)
		if w == 0 {
			continue
		}
		if x+w > maxX {
			break
		}
		s.SetContent(x, y, r, nil, st)
		x += w
	}
	return x
}

// textWidth returns the screen width of a plain one-line string.
func textWidth(s string) int { return runewidth.StringWidth(s) }

// dropLastRune removes the last character of s.
func dropLastRune(s string) string {
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}
