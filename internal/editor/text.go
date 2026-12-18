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

// wrapRow is one screen row of a wrapped line: cells [start, end) drawn
// after indent blank columns.
type wrapRow struct{ start, end, indent int }

// wrapLine splits a laid-out line into rows of at most width columns. It
// breaks after a space where it can, and indents the rows after the first
// like the line itself (unless that would leave less than half the width).
func wrapLine(cells []cell, width int) []wrapRow {
	if width < 1 {
		width = 1
	}
	if len(cells) <= width {
		return []wrapRow{{0, len(cells), 0}}
	}
	lead := 0
	for lead < len(cells) && cells[lead].r == ' ' {
		lead++
	}
	indent := lead
	if indent > width/2 {
		indent = 0
	}
	var rows []wrapRow
	i, ind := 0, 0
	for {
		room := width - ind
		if len(cells)-i <= room {
			return append(rows, wrapRow{i, len(cells), ind})
		}
		cut := i + room
		minK := i + 1
		if i == 0 {
			minK = lead + 1 // never break inside the leading indentation
		}
		if c := cells[cut]; c.r == ' ' && !c.ctrl && cut > minK-1 {
			// The row ends exactly at a word: break at the space after it,
			// which is left off both rows.
			rows = append(rows, wrapRow{i, cut, ind})
			i, ind = cut+1, indent
			continue
		}
		soft := false
		for k := cut; k > minK; k-- {
			if c := cells[k-1]; c.r == ' ' && !c.ctrl {
				cut, soft = k, true
				break
			}
		}
		if !soft && cells[cut].r == 0 && cut > i+1 {
			cut-- // don't split a wide character
		}
		rows = append(rows, wrapRow{i, cut, ind})
		i, ind = cut, indent
	}
}

// rowOfCell returns which row of rows shows cell index ci, and its column.
// A position at the end of the line belongs to the last row.
func rowOfCell(rows []wrapRow, ci int) (row, col int) {
	row = len(rows) - 1
	for k := 1; k < len(rows); k++ {
		if ci < rows[k].start {
			row = k - 1
			break
		}
	}
	return row, rows[row].indent + ci - rows[row].start
}
