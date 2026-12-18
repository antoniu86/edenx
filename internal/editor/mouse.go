package editor

import "github.com/gdamore/tcell/v2"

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

// clickText moves the cursor to the character under (x, y); a drag extends
// the selection from where the button went down.
func (e *Editor) clickText(x, y int, dragging bool) {
	w, h := e.screen.Size()
	textX, cw := e.textArea(w)
	top := e.textTop()
	if y < top || y >= h-1 || x < textX-e.gutterWidth() {
		return
	}
	e.mode = ModeEdit
	buf := e.currentBuffer()
	tw := e.cfg.TabWidthOrDefault()
	contentRow := y - top
	col := max(x-textX, 0)

	row, off := len(buf.lines)-1, len(buf.lines[len(buf.lines)-1])
	visual := 0
	for r := buf.topLine; r < len(buf.lines); r++ {
		cells := layoutLine(buf.lines[r], tw)
		rows := wrapLine(cells, cw)
		if visual+len(rows) > contentRow {
			wr := rows[contentRow-visual]
			idx := wr.start + max(col-wr.indent, 0)
			last := wr.end
			if wr.end < len(cells) {
				last = wr.end - 1 // past the end of a wrapped row: its last character
			}
			idx = min(idx, last)
			row, off = r, len(buf.lines[r])
			if idx < len(cells) {
				off = cells[idx].off
			}
			break
		}
		visual += len(rows)
	}

	if dragging {
		if !buf.selActive {
			buf.StartSelection()
		}
	} else {
		buf.ClearSelection()
	}
	buf.ResetGoalCol()
	buf.SetCursor(row, off)
	if dragging && buf.cursor == buf.selAnchor {
		buf.ClearSelection()
	}
}
