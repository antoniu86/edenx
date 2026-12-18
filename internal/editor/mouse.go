package editor

import "github.com/gdamore/tcell/v2"

const scrollLines = 3 // lines scrolled per wheel tick

func (e *Editor) handleMouse(ev *tcell.EventMouse) {
	x, y := ev.Position()
	btn := ev.Buttons()
	_, h := e.screen.Size()
	w, _ := e.screen.Size()
	contentWidth := w - e.gutterWidth()
	contentTop := 1

	switch {
	case btn&tcell.WheelUp != 0:
		e.scrollUp(scrollLines)
	case btn&tcell.WheelDown != 0:
		e.scrollDown(scrollLines)
	case btn&tcell.Button1 != 0 && e.mode == ModeEdit: // not behind a prompt or overlay
		if y == 0 {
			e.handleTabBarClick(x)
		} else if y >= contentTop && y < h-1 {
			e.handleContentClick(x, y-contentTop, contentWidth)
		}
	}
}

// handleTabBarClick switches to the tab the user clicked on.
func (e *Editor) handleTabBarClick(x int) {
	pos := 0
	for i, buf := range e.buffers {
		end := pos + textWidth(" "+buf.TabLabel()+" ")
		if x >= pos && x < end {
			e.activeIdx = i
			return
		}
		pos = end + 1 // │ separator
	}
}

// handleContentClick moves the cursor to the buffer position under the click.
func (e *Editor) handleContentClick(sx, contentRow, contentWidth int) {
	buf := e.currentBuffer()
	tw := e.cfg.TabWidthOrDefault()

	if contentWidth <= 0 {
		return
	}

	// Walk visual rows from topLine to find which buffer line the click lands on.
	visual := 0
	for r := buf.topLine; r < len(buf.lines); r++ {
		cells := layoutLine(buf.lines[r], tw)
		vrows := visualRows(len(cells), contentWidth)

		if visual+vrows > contentRow {
			chunk := contentRow - visual // which wrapped chunk within the line
			col := sx - e.gutterWidth()  // column within the content area
			if col < 0 {
				col = 0
			}
			displayIdx := chunk*contentWidth + col // index into the line's cells

			byteOffset := len(buf.lines[r])
			if displayIdx < len(cells) {
				byteOffset = cells[displayIdx].off
			}

			buf.ClearSelection()
			buf.ResetGoalCol()
			buf.SetCursor(r, byteOffset)
			return
		}
		visual += vrows
	}

	// Click below last line — move to end of file.
	last := len(buf.lines) - 1
	buf.ClearSelection()
	buf.SetCursor(last, len(buf.lines[last]))
}

func (e *Editor) scrollUp(n int) {
	buf := e.currentBuffer()
	buf.topLine = clamp(buf.topLine-n, 0, len(buf.lines)-1)
	buf.moveVertical(buf.cursor.Row - n)
}

func (e *Editor) scrollDown(n int) {
	buf := e.currentBuffer()
	buf.topLine = clamp(buf.topLine+n, 0, len(buf.lines)-1)
	buf.moveVertical(buf.cursor.Row + n)
}
