package editor

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
)

const (
	sideMinTotal = 70 // narrower terminals don't show the sidebar
	sideMinW     = 16 // narrowest the list can be made
	sideMinText  = 40 // columns always left for the text
)

// sideWidth returns the file list's width (border included) in a window w
// columns wide: the width the user set, or about a quarter of the window.
func (e *Editor) sideWidth(w int) int {
	if n := e.cfg.SidebarWidth; n > 0 {
		return clamp(n, sideMinW, max(sideMinW, w-sideMinText))
	}
	return clamp(w/4, 24, 40)
}

// setSideWidth sets and remembers the file list's width.
func (e *Editor) setSideWidth(n int) {
	w, _ := e.screen.Size()
	e.cfg.SidebarWidth = clamp(n, sideMinW, max(sideMinW, w-sideMinText))
	_ = e.cfg.Save()
}

// sidebar is the Ctrl+B file list: the root folder as a tree.
type sidebar struct {
	open     bool
	expanded map[string]bool // folders shown open, by path
	idx, top int
	rows     []sideRow
}

type sideRow struct {
	path  string
	name  string
	dir   bool
	depth int
}

// sideVisible reports whether the sidebar is drawn at this width.
func (e *Editor) sideVisible(w int) bool {
	return e.side.open && w >= sideMinTotal
}

// toggleSidebar is Ctrl+B: show the file list and give it the keyboard, or
// hide it.
func (e *Editor) toggleSidebar() {
	if e.side.open {
		e.side.open = false
		if e.mode == ModeSidebar {
			e.mode = ModeEdit
		}
		return
	}
	w, _ := e.screen.Size()
	if w < sideMinTotal {
		e.setStatus("The file list needs a window at least " + strconv.Itoa(sideMinTotal) + " columns wide. Ctrl+P opens files.")
		return
	}
	if e.side.expanded == nil {
		e.side.expanded = map[string]bool{e.root: true}
	}
	e.side.open = true
	e.rebuildSide()
	// Start on the file being edited, if it is in the list.
	if cur := e.currentBuffer().filename; cur != "" {
		for i, r := range e.side.rows {
			if !r.dir && sameFile(r.path, cur) {
				e.side.idx = i
			}
		}
	}
	e.mode = ModeSidebar
}

// rebuildSide lists the rows of the tree that are visible now.
func (e *Editor) rebuildSide() {
	s := &e.side
	s.rows = s.rows[:0]
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.SliceStable(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, en := range entries {
			if strings.HasPrefix(en.Name(), ".") {
				continue
			}
			p := filepath.Join(dir, en.Name())
			s.rows = append(s.rows, sideRow{path: p, name: en.Name(), dir: en.IsDir(), depth: depth})
			if en.IsDir() && s.expanded[p] {
				walk(p, depth+1)
			}
		}
	}
	s.rows = append(s.rows, sideRow{path: e.root, name: filepath.Base(e.root), dir: true})
	if s.expanded[e.root] {
		walk(e.root, 1)
	}
	s.idx = clamp(s.idx, 0, len(s.rows)-1)
}

// sideActivate opens the selected file, or opens/closes the selected folder.
func (e *Editor) sideActivate(i int) {
	s := &e.side
	if i < 0 || i >= len(s.rows) {
		return
	}
	s.idx = i
	r := s.rows[i]
	if r.dir {
		s.expanded[r.path] = !s.expanded[r.path]
		e.rebuildSide()
		return
	}
	e.mode = ModeEdit
	if err := e.OpenFile(r.path); err != nil {
		e.setError(err.Error())
	}
}

func (e *Editor) handleSidebarKey(ev *tcell.EventKey) {
	s := &e.side
	switch ev.Key() {
	case tcell.KeyEscape:
		e.mode = ModeEdit
	case tcell.KeyCtrlB:
		e.toggleSidebar()
	case tcell.KeyUp:
		s.idx = max(s.idx-1, 0)
	case tcell.KeyDown:
		s.idx = min(s.idx+1, len(s.rows)-1)
	case tcell.KeyPgUp:
		s.idx = max(s.idx-10, 0)
	case tcell.KeyPgDn:
		s.idx = max(min(s.idx+10, len(s.rows)-1), 0)
	case tcell.KeyEnter:
		e.sideActivate(s.idx)
	case tcell.KeyRight:
		if r := s.rows[s.idx]; r.dir && !s.expanded[r.path] {
			e.sideActivate(s.idx)
		}
	case tcell.KeyLeft:
		r := s.rows[s.idx]
		if r.dir && s.expanded[r.path] {
			e.sideActivate(s.idx)
			return
		}
		// Jump to the parent folder.
		for i := s.idx - 1; i >= 0; i-- {
			if s.rows[i].dir && s.rows[i].depth < r.depth {
				s.idx = i
				return
			}
		}
	case tcell.KeyCtrlP:
		e.openFinder()
	case tcell.KeyCtrlQ:
		e.tryQuit()
	case tcell.KeyRune:
		w, _ := e.screen.Size()
		switch ev.Rune() {
		case '<', ',':
			e.setSideWidth(e.sideWidth(w) - 2)
		case '>', '.':
			e.setSideWidth(e.sideWidth(w) + 2)
		}
	}
}

// sideSelectedPath is the full path of the selected row, for the status bar.
func (e *Editor) sideSelectedPath() string {
	s := &e.side
	if s.idx < 0 || s.idx >= len(s.rows) {
		return ""
	}
	r := s.rows[s.idx]
	abs, _ := filepath.Abs(r.path)
	p := e.displayPath(abs)
	if r.dir && p != "." {
		p += "/"
	}
	if p == "." {
		p = filepath.Base(e.root) + "/"
	}
	return p
}

// drawSidebar draws the file list in columns [0, sw) below the tab bar.
func (e *Editor) drawSidebar(top, height, sw int) {
	t := e.theme
	s := &e.side
	sideWidth := sw
	bg := st(t.EditorFg, t.SideBg)
	focused := e.mode == ModeSidebar
	listH := height - 1 // last row holds the hint
	if s.idx < s.top {
		s.top = s.idx
	}
	if s.idx >= s.top+listH {
		s.top = s.idx - listH + 1
	}
	cur := e.currentBuffer().filename
	for k := 0; k < height; k++ {
		y := top + k
		e.fill(0, y, sideWidth-1, bg)
		e.screen.SetContent(sideWidth-1, y, '│', nil, st(t.FieldBg, t.SideBg))
		i := s.top + k
		if k == height-1 {
			label := " hide"
			if !focused {
				label = " files"
			}
			cx := e.text(1, y, sideWidth-1, "^B", st(t.EditorFg, t.SideBg).Bold(true))
			e.text(cx, y, sideWidth-1, label, st(t.DimFg, t.SideBg))
			continue
		}
		if i >= len(s.rows) {
			continue
		}
		r := s.rows[i]
		rowBg := t.SideBg
		if i == s.idx && focused {
			rowBg = t.SelectBg
			e.fill(0, y, sideWidth-1, st(t.EditorFg, rowBg))
		}
		indent := strings.Repeat("  ", r.depth)
		icon, iconFg := "  ", t.DimFg
		fg := t.DimFg
		switch {
		case r.dir && s.expanded[r.path]:
			icon, fg = "▾ ", t.EditorFg
		case r.dir:
			icon = "▸ "
		case strings.HasSuffix(r.name, ".ednx"):
			icon, iconFg, fg = "◆ ", t.Warn, t.Warn
		}
		bold := r.depth == 0
		if !r.dir && cur != "" && sameFile(r.path, cur) {
			fg, bold = t.EditorFg, true
		}
		cx := e.text(1, y, sideWidth-1, indent, st(fg, rowBg))
		cx = e.text(cx, y, sideWidth-1, icon, st(iconFg, rowBg))
		e.text(cx, y, sideWidth-1, truncateMiddle(r.name, sideWidth-1-cx), st(fg, rowBg).Bold(bold))
		idx := i
		e.addHit(0, sideWidth-1, y, func() {
			e.mode = ModeSidebar
			e.sideActivate(idx)
		})
	}
}
