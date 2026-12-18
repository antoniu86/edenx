package editor

import (
	"time"

	"github.com/gdamore/tcell/v2"
)

const scrollLines = 3 // lines scrolled per wheel tick

func (e *Editor) handleMouse(ev *tcell.EventMouse) {
	x, y := ev.Position()
	btn := ev.Buttons()
	pressed := btn&tcell.Button1 != 0 && e.mouseBtn&tcell.Button1 == 0
	dragging := btn&tcell.Button1 != 0 && e.mouseBtn&tcell.Button1 != 0
	e.mouseBtn = btn

	switch {
	case btn&tcell.WheelUp != 0:
		e.wheel(-scrollLines)
		return
	case btn&tcell.WheelDown != 0:
		e.wheel(scrollLines)
		return
	}

	// Dragging the file list's border sets its width.
	w, h := e.screen.Size()
	if e.dragSide {
		if btn&tcell.Button1 == 0 {
			e.dragSide = false
			e.setSideWidth(e.cfg.SidebarWidth)
			return
		}
		e.cfg.SidebarWidth = clamp(x+1, sideMinW, max(sideMinW, w-sideMinText))
		return
	}
	if pressed && e.sideVisible(w) && x == e.sideWidth(w)-1 && y >= 1 && y < h-1 &&
		(e.mode == ModeEdit || e.mode == ModeSidebar) {
		e.dragSide = true
		e.cfg.SidebarWidth = e.sideWidth(w)
		return
	}

	if pressed {
		// Clickable things drawn on top come last, so look from the end.
		for i := len(e.hits) - 1; i >= 0; i-- {
			h := e.hits[i]
			if y == h.y && x >= h.x0 && x < h.x1 {
				e.statusMsg = ""
				h.run()
				return
			}
		}
	}
	if (pressed || dragging) && (e.mode == ModeEdit || e.mode == ModeSidebar) {
		e.clickText(x, y, dragging)
	}
}

// wheel scrolls whatever is under the mouse: an open list or the text.
func (e *Editor) wheel(n int) {
	switch e.mode {
	case ModeFinder:
		if f := e.finder; f != nil {
			f.idx = clamp(f.idx+n, 0, max(len(f.results)-1, 0))
		}
	case ModeSidebar:
		e.side.idx = clamp(e.side.idx+n, 0, max(len(e.side.rows)-1, 0))
	case ModeHelp:
		e.helpScroll += n
	case ModeEdit, ModeFind:
		buf := e.currentBuffer()
		buf.topLine = clamp(buf.topLine+n, 0, len(buf.lines)-1)
		buf.moveVertical(buf.cursor.Row + n)
	}
}

// Click units: what a drag extends by after a single, double or triple click.
const (
	unitChar = iota
	unitWord
	unitLine
)

const multiClickTime = 400 * time.Millisecond

// textPosAt returns the buffer position under screen cell (x, y), or false
// when (x, y) is not over the text.
func (e *Editor) textPosAt(x, y int) (Pos, bool) {
	w, h := e.screen.Size()
	textX, cw := e.textArea(w)
	top := e.textTop()
	if y < top || y >= h-1 || x < textX-e.gutterWidth() {
		return Pos{}, false
	}
	buf := e.currentBuffer()
	tw := e.cfg.TabWidthOrDefault()
	contentRow := y - top
	col := max(x-textX, 0)

	last := len(buf.lines) - 1
	p := Pos{last, len(buf.lines[last])}
	visual := 0
	for r := buf.topLine; r < len(buf.lines); r++ {
		cells := layoutLine(buf.lines[r], tw)
		rows := wrapLine(cells, cw)
		if visual+len(rows) > contentRow {
			wr := rows[contentRow-visual]
			idx := wr.start + max(col-wr.indent, 0)
			end := wr.end
			if wr.end < len(cells) {
				end = wr.end - 1 // past the end of a wrapped row: its last character
			}
			idx = min(idx, end)
			p = Pos{r, len(buf.lines[r])}
			if idx < len(cells) {
				p.Col = cells[idx].off
			}
			break
		}
		visual += len(rows)
	}
	return p, true
}

// clickText handles the left button over the text: a click places the
// cursor, a double click selects a word, a triple click the line, and a
// drag extends the selection by the same unit.
func (e *Editor) clickText(x, y int, dragging bool) {
	p, ok := e.textPosAt(x, y)
	if !ok {
		return
	}
	e.mode = ModeEdit
	buf := e.currentBuffer()
	buf.ResetGoalCol()

	if !dragging {
		now := time.Now()
		if now.Sub(e.lastClick) < multiClickTime && p.Row == e.lastClickPos.Row &&
			abs(p.Col-e.lastClickPos.Col) <= 1 && e.clickUnit < unitLine {
			e.clickUnit++
		} else {
			e.clickUnit = unitChar
		}
		e.lastClick, e.lastClickPos = now, p
		switch e.clickUnit {
		case unitChar:
			buf.ClearSelection()
			buf.SetCursor(p.Row, p.Col)
		case unitWord:
			e.clickFrom, e.clickTo = buf.WordAt(p)
			buf.SelectRange(e.clickFrom, e.clickTo)
		case unitLine:
			e.clickFrom, e.clickTo = buf.LineRange(p.Row)
			buf.SelectRange(e.clickFrom, e.clickTo)
		}
		return
	}

	// Dragging: extend from where the button went down, by the click's unit.
	switch e.clickUnit {
	case unitChar:
		if !buf.selActive {
			buf.StartSelection()
		}
		buf.SetCursor(p.Row, p.Col)
		if buf.cursor == buf.selAnchor {
			buf.ClearSelection()
		}
	default:
		from, to := buf.WordAt(p)
		if e.clickUnit == unitLine {
			from, to = buf.LineRange(p.Row)
		}
		if posLess(from, e.clickFrom) {
			buf.SelectRange(e.clickTo, from) // dragging up: anchor at the far end
		} else {
			buf.SelectRange(e.clickFrom, maxPos(to, e.clickTo))
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func maxPos(a, b Pos) Pos {
	if posLess(a, b) {
		return b
	}
	return a
}
