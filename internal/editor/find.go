package editor

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// openFind is Ctrl+F (replace=false) and Ctrl+R (replace=true). A one-line
// selection becomes the search term; otherwise the last term comes back,
// ready to be typed over.
func (e *Editor) openFind(replace bool) {
	buf := e.currentBuffer()
	if sel := buf.SelectedText(); sel != "" && !strings.Contains(sel, "\n") {
		e.searchTerm = sel
		e.findFresh = false
	} else {
		e.findFresh = e.searchTerm != ""
	}
	if replace && buf.IsReadOnly() {
		replace = false
		e.setStatus("[Read-only] — find only")
	}
	e.replaceOpen = e.replaceOpen && e.mode == ModeFind || replace
	e.searchField = 0
	if replace && e.searchTerm != "" && !e.findFresh {
		e.searchField = 1
	}
	if e.mode != ModeFind {
		e.findOrigin = buf.cursor
		if buf.selActive {
			start := buf.selAnchor
			if posLess(buf.cursor, start) {
				start = buf.cursor
			}
			e.findOrigin = start
		}
	}
	buf.ClearSelection()
	e.mode = ModeFind
	e.updateSearchMatches()
}

func (e *Editor) closeFind() {
	e.mode = ModeEdit
	e.findFresh = false
}

func (e *Editor) handleFindKey(ev *tcell.EventKey) {
	alt := ev.Modifiers()&tcell.ModAlt != 0
	switch ev.Key() {
	case tcell.KeyEscape:
		e.closeFind()
	case tcell.KeyUp:
		e.prevMatch()
	case tcell.KeyDown:
		e.nextMatch()
	case tcell.KeyEnter:
		if e.searchField == 1 {
			e.replaceCurrentMatch()
		} else {
			e.nextMatch()
		}
	case tcell.KeyTab, tcell.KeyBacktab:
		if e.replaceOpen {
			e.searchField = 1 - e.searchField
			e.findFresh = false
		}
	case tcell.KeyCtrlF:
		e.searchField = 0
	case tcell.KeyCtrlR:
		if !e.currentBuffer().IsReadOnly() {
			e.replaceOpen = true
			e.searchField = 1
			e.findFresh = false
		}
	case tcell.KeyCtrlA:
		if e.replaceOpen {
			e.replaceAllMatches()
		}
	case tcell.KeyCtrlG: // older shortcut for regex
		e.regexMode = !e.regexMode
		e.updateSearchMatches()
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if e.searchField == 1 {
			e.replaceTerm = dropLastRune(e.replaceTerm)
			return
		}
		if e.findFresh {
			e.searchTerm = ""
		} else {
			e.searchTerm = dropLastRune(e.searchTerm)
		}
		e.findFresh = false
		e.updateSearchMatches()
	case tcell.KeyRune:
		r := ev.Rune()
		if alt {
			switch r {
			case 'c', 'C':
				e.caseInsensitive = !e.caseInsensitive
				e.updateSearchMatches()
			case 'r', 'R':
				e.regexMode = !e.regexMode
				e.updateSearchMatches()
			}
			return
		}
		e.findType(string(r))
	case tcell.KeyCtrlQ:
		e.closeFind()
		e.tryQuit()
	}
}

// findType adds typed or pasted text to the active field of the find box.
func (e *Editor) findType(s string) {
	if e.searchField == 1 {
		e.replaceTerm += s
		return
	}
	if e.findFresh {
		e.searchTerm = ""
		e.findFresh = false
	}
	e.searchTerm += s
	e.updateSearchMatches()
}

// updateSearchMatches finds the term again and moves to the first match at
// or after the place the search started from.
func (e *Editor) updateSearchMatches() {
	matches, err := e.currentBuffer().FindMatches(e.searchTerm, e.caseInsensitive, e.regexMode)
	e.statusMsg = ""
	if err != nil {
		e.searchRegex = nil
		e.matches = nil
		e.matchIdx = 0
		e.setError("Invalid regex: " + err.Error())
		return
	}
	// Cache compiled regex for use in replacement expansion.
	e.searchRegex = nil
	if e.regexMode && e.searchTerm != "" {
		prefix := ""
		if e.caseInsensitive {
			prefix = "(?i)"
		}
		e.searchRegex, _ = regexp.Compile(prefix + e.searchTerm)
	}
	e.matches = matches
	e.matchIdx = 0
	e.wrapped = false
	if len(e.matches) == 0 {
		return
	}
	o := e.findOrigin
	e.matchIdx = sort.Search(len(matches), func(i int) bool {
		m := matches[i].Start
		return m.Row > o.Row || (m.Row == o.Row && m.Col >= o.Col)
	})
	if e.matchIdx == len(matches) {
		e.matchIdx = 0
		e.wrapped = true
	}
	e.jumpToMatch(e.matchIdx)
}

func (e *Editor) jumpToMatch(idx int) {
	if len(e.matches) == 0 {
		return
	}
	m := e.matches[idx]
	buf := e.currentBuffer()
	buf.SetCursor(m.Start.Row, m.Start.Col)
	buf.ResetGoalCol()
}

func (e *Editor) nextMatch() {
	if len(e.matches) == 0 {
		return
	}
	e.matchIdx++
	e.wrapped = e.matchIdx == len(e.matches)
	e.matchIdx %= len(e.matches)
	e.jumpToMatch(e.matchIdx)
	e.findOrigin = e.matches[e.matchIdx].Start
}

func (e *Editor) prevMatch() {
	if len(e.matches) == 0 {
		return
	}
	e.wrapped = e.matchIdx == 0
	e.matchIdx = (e.matchIdx - 1 + len(e.matches)) % len(e.matches)
	e.jumpToMatch(e.matchIdx)
	e.findOrigin = e.matches[e.matchIdx].Start
}

func (e *Editor) replaceCurrentMatch() {
	if len(e.matches) == 0 {
		return
	}
	buf := e.currentBuffer()
	if buf.IsReadOnly() {
		e.setStatus("[Read-only]")
		return
	}
	m := e.matches[e.matchIdx]
	buf.ReplaceMatch(m, e.expandReplacement(m))
	e.findOrigin = buf.cursor // carry on after the replacement
	e.updateSearchMatches()
}

func (e *Editor) replaceAllMatches() {
	buf := e.currentBuffer()
	if buf.IsReadOnly() {
		e.setStatus("[Read-only]")
		return
	}
	// Collect fresh matches; ReplaceAll works back-to-front to keep offsets
	// valid and makes the whole replacement one undo step.
	matches, _ := FindAll(buf.lines, e.searchTerm, e.caseInsensitive, e.regexMode)
	buf.ReplaceAll(matches, e.expandReplacement)
	e.closeFind()
	e.matches = nil
	e.setStatus("Replaced " + strconv.Itoa(len(matches)) + " " + plural(len(matches), "match", "matches"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// expandReplacement returns the replacement string for match m, expanding
// regex capture groups ($1, $2 …) when regex mode is active.
func (e *Editor) expandReplacement(m Match) string {
	if !e.regexMode || e.searchRegex == nil {
		return e.replaceTerm
	}
	line := e.currentBuffer().lines[m.Start.Row]
	matched := line[m.Start.Col:m.End.Col]
	return RegexExpand(e.searchRegex, matched, e.replaceTerm)
}

// matchesOnRow returns the range of e.matches that start on buffer row.
func (e *Editor) matchesOnRow(row int) (int, int) {
	lo := sort.Search(len(e.matches), func(i int) bool { return e.matches[i].Start.Row >= row })
	hi := lo
	for hi < len(e.matches) && e.matches[hi].Start.Row == row {
		hi++
	}
	return lo, hi
}

// drawFind draws the find box at the top right of the text area.
func (e *Editor) drawFind(right, top, avail int) {
	t := e.theme
	bw := min(46, avail-1)
	if bw < 24 {
		return
	}
	bh := 3
	if e.replaceOpen {
		bh = 4
	}
	bx := right - bw - 1
	e.box(bx, top, bw, bh, t.DimFg, "", "", t.EditorFg)
	dim := st(t.DimFg, t.PanelBg)
	fieldW := bw - 22
	maxX := bx + bw - 1

	x := e.text(bx+2, top+1, maxX, "Find ", dim)
	term := e.searchTerm
	cx := e.field(x, top+1, fieldW, term)
	if e.findFresh && term != "" {
		// Shown selected: typing replaces it.
		e.field(x, top+1, fieldW, "")
		cx = e.text(x+1, top+1, x+fieldW-1, truncate(term, fieldW-2), st(t.SelectFg, t.SelectBg))
	}
	findCursor := cx
	count := "0/0"
	if len(e.matches) > 0 {
		count = strconv.Itoa(e.matchIdx+1) + "/" + strconv.Itoa(len(e.matches))
	} else if e.searchTerm == "" {
		count = ""
	}
	countStyle := st(t.EditorFg, t.PanelBg).Bold(true)
	if count == "0/0" {
		countStyle = st(t.Danger, t.PanelBg).Bold(true)
	}
	cx = x + fieldW + 1
	e.text(cx, top+1, maxX, count, countStyle)
	cx = bx + bw - 8
	caseSt, reSt := dim, dim
	if !e.caseInsensitive {
		caseSt = st(t.Accent, t.PanelBg).Bold(true)
	}
	if e.regexMode {
		reSt = st(t.Accent, t.PanelBg).Bold(true)
	}
	ax := e.text(cx, top+1, maxX, "Aa", caseSt)
	e.addHit(cx, ax, top+1, func() { e.caseInsensitive = !e.caseInsensitive; e.updateSearchMatches() })
	rx := e.text(ax+1, top+1, maxX, ".*", reSt)
	e.addHit(ax+1, rx, top+1, func() { e.regexMode = !e.regexMode; e.updateSearchMatches() })
	e.addHit(x, x+fieldW, top+1, func() { e.searchField = 0 })

	replCursor := 0
	if e.replaceOpen {
		x = e.text(bx+2, top+2, maxX, "With ", dim)
		replCursor = e.field(x, top+2, fieldW, e.replaceTerm)
		e.text(x+fieldW+1, top+2, maxX, "⏎ one ^A all", dim)
		e.addHit(x, x+fieldW, top+2, func() { e.searchField = 1; e.findFresh = false })
	}
	if e.searchField == 1 && e.replaceOpen {
		e.screen.ShowCursor(replCursor, top+2)
	} else {
		e.screen.ShowCursor(findCursor, top+1)
	}
}
