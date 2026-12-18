package editor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// gutterWidth returns the width of the line-number column: at least four
// digits, more for long files, plus a space.
func (e *Editor) gutterWidth() int {
	return max(4, len(strconv.Itoa(e.currentBuffer().LineCount()))) + 1
}

// textTop is the first screen row of the text: 1, or 2 under a warning bar.
func (e *Editor) textTop() int {
	if b := e.currentBuffer(); b.diskChanged || b.diskGone {
		return 2
	}
	return 1
}

// textArea returns where the text is drawn: its first column and width.
func (e *Editor) textArea(w int) (x, width int) {
	x = e.gutterWidth()
	if e.sideVisible(w) {
		x += e.sideWidth(w)
	}
	return x, max(w-x, 1)
}

// draw renders the whole editor.
//
//	row 0:        tab bar (the sidebar's title on its left when it is open)
//	rows 1..h-2:  sidebar (optional) and text
//	row h-1:      status bar
func (e *Editor) draw() {
	t := e.theme
	if b := e.currentBuffer(); b != e.curBuf {
		e.prevBuf, e.curBuf = e.curBuf, b
	}
	e.hits = e.hits[:0]
	e.screen.HideCursor()
	e.screen.Fill(' ', st(t.EditorFg, t.EditorBg))
	w, h := e.screen.Size()
	if w < 20 || h < 5 {
		e.text(0, 0, w, "eden: window too small", st(t.EditorFg, t.EditorBg))
		e.screen.Show()
		return
	}
	side := 0
	if e.sideVisible(w) {
		side = e.sideWidth(w)
	}
	contentTop, contentH := e.textTop(), h-1-e.textTop()

	e.drawTabBar(side, w)
	if side > 0 {
		e.drawSidebar(1, h-2, side)
	}
	if contentTop > 1 {
		e.drawDiskBar(side, 1, w)
	}
	e.drawContent(side, contentTop, contentH, w)
	if e.mode == ModeEdit {
		buf := e.currentBuffer()
		textX, textW := e.textArea(w)
		tw := e.cfg.TabWidthOrDefault()
		if row := buf.cursorRowFromTop(textW, tw, contentH); row < contentH {
			_, col := buf.cursorInLine(textW, tw)
			e.screen.ShowCursor(textX+col, contentTop+row)
		}
	}
	if e.mode == ModeFind {
		e.drawFind(w, contentTop, w-side)
	}

	modal := e.mode == ModeDialog || e.mode == ModeFinder || e.mode == ModeHelp
	if modal {
		e.dimScreen()
		e.hits = e.hits[:0] // nothing behind an open dialog is clickable
	}
	e.drawStatusBar(h-1, w)
	switch e.mode {
	case ModeDialog:
		if e.dlg != nil {
			e.drawDialog(w, h)
		}
	case ModeFinder:
		e.drawFinder(w, h)
	case ModeHelp:
		e.drawHelp(w, h)
	}
	e.screen.Show()
}

// drawTabBar draws the tabs on row 0, from column side.
func (e *Editor) drawTabBar(side, w int) {
	t := e.theme
	bar := st(t.TabFg, t.TabBg)
	e.fill(0, 0, w, bar)
	if side > 0 {
		e.fill(0, 0, side, st(t.DimFg, t.SideBg))
		e.text(1, 0, side, "FILES", st(t.DimFg, t.SideBg).Bold(true))
	}

	label := func(b *Buffer) string { return truncate(b.DisplayName(), 28) }
	width := func(b *Buffer) int {
		n := 1 + textWidth(label(b)) + 3
		if b.encrypted {
			n += 2
		}
		if b.diskChanged || b.diskGone {
			n += 2
		}
		return n
	}
	// Scroll the tabs so the active one is visible.
	start, avail := 0, w-side
	for start < e.activeIdx {
		sum := 1
		for i := start; i <= e.activeIdx; i++ {
			sum += width(e.buffers[i])
		}
		if sum <= avail {
			break
		}
		start++
	}
	x := side
	if start > 0 {
		x = e.text(x, 0, w, "‹", bar)
	}
	for i := start; i < len(e.buffers) && x < w; i++ {
		b := e.buffers[i]
		on := i == e.activeIdx
		bg, fg := t.TabBg, t.TabFg
		if on {
			bg, fg = t.EditorBg, t.EditorFg
		}
		x0 := x
		x = e.text(x, 0, w, " ", st(fg, bg))
		if b.encrypted {
			x = e.text(x, 0, w, "◆ ", st(t.Warn, bg))
		}
		x = e.text(x, 0, w, label(b), st(fg, bg).Bold(on))
		if b.diskChanged || b.diskGone {
			x = e.text(x, 0, w, " ⚠", st(t.Warn, bg))
		}
		idx := i
		if b.modified {
			x = e.text(x, 0, w, " ● ", st(t.Accent, bg))
			e.addHit(x0, x, 0, func() { e.activeIdx = idx })
		} else {
			e.addHit(x0, x+1, 0, func() { e.activeIdx = idx })
			cx := x
			x = e.text(x, 0, w, " × ", st(t.DimFg, bg))
			e.addHit(cx+1, cx+2, 0, func() { e.closeTab(idx) })
		}
	}
}

// drawContent draws the text from column x0, with soft wrap at spaces.
func (e *Editor) drawContent(x0, top, height, w int) {
	buf := e.currentBuffer()
	t := e.theme
	tw := e.cfg.TabWidthOrDefault()
	gw := e.gutterWidth()
	textX, cw := e.textArea(w)
	buf.UpdateScroll(height, cw, tw)

	synDef := synDefForFile(buf.filename)
	var bracketA, bracketB Pos
	hasBracket := false
	if e.mode == ModeEdit {
		bracketA, bracketB, hasBracket = findMatchingBracket(buf)
	}
	searching := e.mode == ModeFind

	screenRow := 0
	for bufRow := buf.topLine; screenRow < height && bufRow < buf.LineCount(); bufRow++ {
		line := buf.Line(bufRow)
		cells := layoutLine(line, tw)
		rows := wrapLine(cells, cw)
		isCur := bufRow == buf.cursor.Row
		bg := t.EditorBg
		if isCur {
			bg = t.CurLineBg
		}
		var synToks []SynToken
		if synDef != nil {
			synToks = tokenizeLine(line, synDef)
		}
		mlo, mhi := 0, 0
		if searching {
			mlo, mhi = e.matchesOnRow(bufRow)
		}

		for ri, r := range rows {
			if screenRow >= height {
				break
			}
			y := top + screenRow
			e.fill(textX, y, cw, st(t.EditorFg, bg))

			gst := st(t.LineNumFg, t.LineNumBg)
			if isCur {
				gst = st(t.EditorFg, bg).Bold(true)
			}
			e.fill(x0, y, gw, gst)
			if ri == 0 {
				e.text(x0, y, x0+gw, fmt.Sprintf("%*d ", gw-1, bufRow+1), gst)
			}

			x := textX + r.indent
			for ci := r.start; ci < r.end; ci++ {
				c := cells[ci]
				if c.r == 0 {
					x++ // second column of a wide character
					continue
				}
				bo := c.off
				s := st(t.EditorFg, bg)
				if c.ctrl {
					s = st(t.LineNumFg, bg)
				} else if synToks != nil && bo < len(synToks) && synToks[bo] != SynPlain {
					s = st(t.synColor(synToks[bo]), bg)
				}
				if hasBracket && ((bufRow == bracketA.Row && bo == bracketA.Col) ||
					(bufRow == bracketB.Row && bo == bracketB.Col)) {
					s = st(t.BracketFg, t.BracketBg)
				}
				if buf.IsSelected(bufRow, bo) {
					s = st(t.SelectFg, t.SelectBg)
				}
				for mi := mlo; mi < mhi; mi++ {
					if MatchContains(e.matches[mi], bufRow, bo) {
						if mi == e.matchIdx {
							s = st(t.CurMatchFg, t.CurMatchBg)
						} else {
							s = st(t.SearchFg, t.SearchBg)
						}
						break
					}
				}
				e.screen.SetContent(x, y, c.r, c.comb, s)
				x++
			}
			screenRow++
		}
	}
	for ; screenRow < height; screenRow++ {
		e.fill(x0, top+screenRow, gw, st(t.LineNumFg, t.LineNumBg))
	}
}

// modeLabel is the coloured word at the left of the status bar.
func (e *Editor) modeLabel() (string, tcell.Color) {
	t := e.theme
	switch e.mode {
	case ModeFind:
		return "FIND", t.Info
	case ModeFinder:
		return "OPEN", t.Info
	case ModeSidebar:
		return "FILES", t.Info
	case ModeHelp:
		return "KEYS", t.Info
	case ModeDialog:
		if e.dlg != nil {
			if e.dlg.tone == toneWarn {
				return e.dlg.mode, t.Warn
			}
			return e.dlg.mode, t.Accent
		}
	}
	if e.currentBuffer().IsReadOnly() {
		return "READ", t.Info
	}
	return "EDIT", t.Accent
}

// drawStatusBar draws the mode label, what is being edited and key hints.
func (e *Editor) drawStatusBar(y, w int) {
	t := e.theme
	bar := st(t.DimFg, t.TabBg)
	strong := st(t.EditorFg, t.TabBg)
	e.fill(0, y, w, bar)

	label, col := e.modeLabel()
	x := e.text(0, y, w, " "+label+" ", st(t.OnColor, col).Bold(true))
	if t.FieldUnder {
		x = e.text(0, y, w, " "+label+" ", st(col, t.TabBg).Bold(true).Reverse(true))
	}
	x++

	buf := e.currentBuffer()
	var right []keyHint
	pos := ""
	switch e.mode {
	case ModeEdit:
		pos = strconv.Itoa(buf.cursor.Row+1) + ":" + strconv.Itoa(buf.CursorCharCol()+1)
		right = []keyHint{{"^P", "open"}, {"^B", "files"}, {"F1", "keys"}}
	case ModeFind:
		right = []keyHint{{"↑↓", "prev/next"}}
		if e.replaceOpen {
			right = append(right, keyHint{"Tab", "field"})
		}
		right = append(right, keyHint{"Alt+C", "case"}, keyHint{"Alt+R", "regex"}, keyHint{"Esc", "close"})
	case ModeFinder:
		right = []keyHint{{"↑↓", "move"}, {"⏎", "open"}, {"Esc", "close"}}
	case ModeSidebar:
		right = []keyHint{{"↑↓", "move"}, {"⏎", "open"}, {"←→", "folders"}, {"<>", "width"}, {"Esc", "back to text"}}
	case ModeHelp:
		right = []keyHint{{"↑↓", "scroll"}, {"Esc", "close"}}
	}
	rightText := ""
	if e.mode == ModeDialog && e.dlg != nil {
		rightText = e.dlg.statusRight
	}

	// What goes on the left.
	type seg struct {
		s     string
		style tcell.Style
	}
	var left []seg
	switch {
	case e.statusMsg != "":
		s := strong
		if e.statusError {
			s = st(t.Danger, t.TabBg).Bold(true)
		}
		left = []seg{{e.statusMsg, s}}
	case e.mode == ModeDialog && e.dlg != nil:
		left = []seg{{e.dlg.statusLeft, bar}}
	case e.mode == ModeFind:
		msg := ""
		switch {
		case e.searchTerm == "":
		case len(e.matches) == 0:
			msg = "No matches"
		default:
			msg = strconv.Itoa(len(e.matches)) + " " + plural(len(e.matches), "match", "matches")
			if e.wrapped {
				msg += " · back at the top"
			}
		}
		left = []seg{{msg, bar}}
	case e.mode == ModeSidebar:
		left = []seg{{e.sideSelectedPath(), strong}}
	case e.mode == ModeFinder || e.mode == ModeHelp:
	default:
		left = []seg{{buf.DisplayName(), strong.Bold(true)}}
		if buf.IsModified() {
			left = append(left, seg{" ●", st(t.Accent, t.TabBg)})
		}
		if lang := langName(buf.filename); lang != "" {
			left = append(left, seg{"  " + lang, bar})
		}
	}
	leftW := 0
	for _, s := range left {
		leftW += textWidth(s.s)
	}

	hintsW := func(hs []keyHint) int {
		n := 0
		for _, h := range hs {
			n += textWidth(h.key) + 1 + textWidth(h.label) + 2
		}
		return n
	}
	rightW := func() int {
		n := hintsW(right) + textWidth(rightText)
		if pos != "" {
			n += textWidth(pos) + 2
			if buf.crlf {
				n += 6
			}
		}
		return n + 1
	}
	// Drop hints until everything fits; the left side may still be cut.
	for len(right) > 0 && x+leftW+2+rightW() > w {
		right = right[1:]
	}
	rx := w - rightW()
	for _, s := range left {
		x = e.text(x, y, rx-1, s.s, s.style)
	}
	if pos != "" {
		rx = e.text(rx, y, w, pos, strong) + 2
		if buf.crlf {
			cx := rx
			rx = e.text(rx, y, w, "CRLF", st(t.Info, t.TabBg).Bold(true)) + 2
			e.addHit(cx, cx+4, y, func() {
				buf.SetLineEndings(false)
				e.setStatus("Line endings: LF from the next save (Ctrl+P > CRLF switches back)")
			})
		}
	}
	for _, h := range right {
		rx = e.text(rx, y, w, h.key, strong.Bold(true))
		rx = e.text(rx, y, w, " "+h.label+"  ", bar)
	}
	if rightText != "" {
		e.text(rx, y, w, rightText, bar)
	}
}

// helpLines is the content of the F1 overlay ("#" marks a heading,
// "|" separates the keys from what they do).
var helpLines = []string{
	"#FILES",
	"Ctrl+P|Open a file or switch tab",
	"Ctrl+P, then >|Every command (themes, line endings…)",
	"Ctrl+B|File list (sidebar)",
	"< / >|In the file list: narrower / wider",
	"Ctrl+S|Save",
	"Ctrl+L|Reload the file from disk",
	"Ctrl+E|Save encrypted (.ednx) / change password",
	"Ctrl+N, Ctrl+T|New tab",
	"Ctrl+W|Close tab",
	"Alt+← / Alt+→|Previous / next tab (or Ctrl+P)",
	"Ctrl+Q|Quit",
	"",
	"#EDIT",
	"Ctrl+Z / Ctrl+Y|Undo / redo",
	"Shift+arrows|Select (or drag with the mouse)",
	"Double-click|Select a word (triple-click: the line)",
	"Ctrl+A|Select all",
	"Ctrl+C / X / V|Copy / cut / paste",
	"Ctrl+D|Duplicate line",
	"Ctrl+K|Delete to end of line",
	"Alt+↑ / Alt+↓|Move line up / down",
	"",
	"#MOVE",
	"Ctrl+← / →|Word left / right",
	"Home / End|Start / end of line",
	"PgUp / PgDn|Page up / down",
	"Ctrl+J|Go to line",
	"",
	"#FIND",
	"Ctrl+F|Find",
	"Ctrl+R|Find and replace",
	"⏎ / ↓, ↑|Next / previous match",
	"Tab|Switch between Find and With",
	"⏎ in With|Replace this match",
	"Ctrl+A|Replace all",
	"Alt+C|Match case on / off",
	"Alt+R|Regex on / off ($1 $2 in With)",
	"",
	"#VIEW",
	"F1|This list",
	"F2|Next colour theme",
	"F3|Read-only on / off",
}

const helpKeyW = 18 // width of the keys column

// drawHelp draws the F1 overlay.
func (e *Editor) drawHelp(w, h int) {
	t := e.theme
	bw := min(66, w-2)
	bh := min(len(helpLines)+3, h-2)
	bx, by := (w-bw)/2, 1
	inner := bh - 3
	maxScroll := max(len(helpLines)-inner, 0)
	e.helpScroll = clamp(e.helpScroll, 0, maxScroll)
	extra := "EdenX " + Version
	if maxScroll > 0 {
		extra += " · ↑↓ more"
	}
	e.box(bx, by, bw, bh, t.DimFg, "Keys", extra, t.EditorFg)
	for row := 0; row < inner; row++ {
		i := e.helpScroll + row
		if i >= len(helpLines) {
			break
		}
		line := helpLines[i]
		y := by + 2 + row
		if strings.HasPrefix(line, "#") {
			e.text(bx+3, y, bx+bw-2, line[1:], st(t.Accent, t.PanelBg).Bold(true))
			continue
		}
		key, what, _ := strings.Cut(line, "|")
		e.text(bx+3, y, bx+bw-2, key, st(t.EditorFg, t.PanelBg).Bold(true))
		e.text(bx+3+helpKeyW, y, bx+bw-2, what, st(t.DimFg, t.PanelBg))
	}
}
