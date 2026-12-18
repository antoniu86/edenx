package editor

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

const (
	finderMaxFiles = 20000
	finderBudget   = 400 * time.Millisecond
	finderMaxShown = 200
)

// finder is the Ctrl+P box: type part of a file name, Enter opens it.
type finder struct {
	query     string
	files     []string // paths relative to the editor's root
	truncated bool
	results   []finderItem
	idx, top  int
}

type finderItem struct {
	path   string // as shown: relative to root, or ~/… / absolute for recents outside it
	abs    string
	hits   map[int]bool // byte offsets of path that matched the query
	score  int
	recent bool
	tab    *Buffer  // an open tab (listed first when nothing is typed)
	cmd    *command // a command (the query starts with >)
}

// section names the group an item is listed under when nothing is typed.
func (it finderItem) section() string {
	switch {
	case it.cmd != nil:
		return "COMMANDS"
	case it.tab != nil:
		return "OPEN TABS"
	case it.recent:
		return "RECENT"
	}
	return "FILES"
}

// openFinder shows the file finder, listing the files under the root.
func (e *Editor) openFinder() {
	files, truncated := indexFiles(e.root)
	e.finder = &finder{files: files, truncated: truncated}
	e.refilter()
	e.mode = ModeFinder
}

// indexFiles lists the files under root, skipping hidden ones and
// node_modules, up to a limit in count and time.
func indexFiles(root string) ([]string, bool) {
	var files []string
	deadline := time.Now().Add(finderBudget)
	truncated := false
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if len(files) >= finderMaxFiles || time.Now().After(deadline) {
			truncated = true
			return filepath.SkipAll
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(files)
	return files, truncated
}

// displayPath shows an absolute path relative to root when it is inside it,
// else with ~ for the home folder.
func (e *Editor) displayPath(abs string) string {
	if rel, err := filepath.Rel(e.root, abs); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(abs, home+string(filepath.Separator)) {
		return "~" + abs[len(home):]
	}
	return abs
}

// refilter rebuilds the result list for the current query.
func (e *Editor) refilter() {
	f := e.finder
	f.results = f.results[:0]
	f.idx, f.top = 0, 0
	if strings.HasPrefix(f.query, ">") {
		e.commandResults(f.query[1:])
		return
	}
	if f.query == "" {
		seen := map[string]bool{}
		// Open tabs first, so Ctrl+P is also the way to switch tabs. The tab
		// you were in before starts selected: Ctrl+P, Enter flips between two.
		if len(e.buffers) > 1 {
			for _, b := range e.buffers {
				item := finderItem{path: "[untitled]", tab: b}
				if b.filename != "" {
					abs, _ := filepath.Abs(b.filename)
					item.path, item.abs = e.displayPath(abs), abs
					seen[abs] = true
				}
				if b == e.prevBuf {
					f.idx = len(f.results)
				}
				f.results = append(f.results, item)
			}
		}
		for _, abs := range e.recent {
			if _, err := os.Stat(abs); err != nil || seen[abs] {
				continue
			}
			seen[abs] = true
			f.results = append(f.results, finderItem{path: e.displayPath(abs), abs: abs, recent: true})
		}
		for _, rel := range f.files {
			if len(f.results) >= finderMaxShown {
				break
			}
			abs := filepath.Join(e.root, filepath.FromSlash(rel))
			if !seen[abs] {
				f.results = append(f.results, finderItem{path: rel, abs: abs})
			}
		}
		return
	}
	for _, rel := range f.files {
		if score, hits, ok := fuzzyMatch(f.query, rel); ok {
			f.results = append(f.results, finderItem{path: rel, abs: filepath.Join(e.root, filepath.FromSlash(rel)), hits: hits, score: score})
		}
	}
	sort.SliceStable(f.results, func(i, j int) bool {
		a, b := f.results[i], f.results[j]
		if a.score != b.score {
			return a.score > b.score
		}
		return len(a.path) < len(b.path)
	})
	if len(f.results) > finderMaxShown {
		f.results = f.results[:finderMaxShown]
	}
}

// fuzzyMatch reports whether the letters of query appear in order in path
// and scores how well: letters in the file name, at the start of a word and
// next to each other count more.
func fuzzyMatch(query, path string) (int, map[int]bool, bool) {
	base := strings.LastIndexByte(path, '/') + 1
	if score, hits, ok := subsequence(query, path, base); ok {
		return score + 50, hits, true
	}
	return subsequence(query, path, 0)
}

func subsequence(query, path string, from int) (int, map[int]bool, bool) {
	q := []rune(strings.ToLower(query))
	hits := map[int]bool{}
	score, qi, prevHit := 0, 0, -2
	prev := rune('/')
	if from > 0 {
		prev, _ = utf8.DecodeLastRuneInString(path[:from])
	}
	for i, r := range path[from:] {
		at := from + i
		if qi < len(q) && unicode.ToLower(r) == q[qi] {
			score += 10
			if prevHit == at-utf8.RuneLen(prev) {
				score += 15
			}
			if strings.ContainsRune("/_-. ", prev) || (unicode.IsLower(prev) && unicode.IsUpper(r)) {
				score += 20
			}
			hits[at] = true
			prevHit = at
			qi++
		}
		prev = r
	}
	if qi < len(q) {
		return 0, nil, false
	}
	return score - len(path)/4, hits, true
}

func (e *Editor) handleFinderKey(ev *tcell.EventKey) {
	f := e.finder
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlP:
		e.closeFinder()
	case tcell.KeyUp:
		f.idx = max(f.idx-1, 0)
	case tcell.KeyDown:
		f.idx = min(f.idx+1, len(f.results)-1)
	case tcell.KeyPgUp:
		f.idx = max(f.idx-10, 0)
	case tcell.KeyPgDn:
		f.idx = max(min(f.idx+10, len(f.results)-1), 0)
	case tcell.KeyEnter:
		if f.idx < len(f.results) {
			e.finderPick(f.results[f.idx])
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		f.query = dropLastRune(f.query)
		e.refilter()
	case tcell.KeyRune:
		f.query += string(ev.Rune())
		e.refilter()
	}
}

func (e *Editor) closeFinder() {
	e.finder = nil
	if e.mode == ModeFinder {
		e.mode = ModeEdit
	}
}

// finderPick switches to a tab, or opens a file.
func (e *Editor) finderPick(it finderItem) {
	if it.cmd != nil {
		e.closeFinder()
		it.cmd.run()
		return
	}
	if it.tab != nil {
		e.closeFinder()
		if i := e.indexOf(it.tab); i >= 0 {
			e.activeIdx = i
		}
		return
	}
	e.finderOpen(it.abs)
}

func (e *Editor) finderOpen(abs string) {
	e.closeFinder()
	if err := e.OpenFile(abs); err != nil {
		e.setError(err.Error())
	}
}

// drawFinder draws the Ctrl+P box.
func (e *Editor) drawFinder(w, h int) {
	f := e.finder
	t := e.theme
	bw := min(64, w-2)
	// As tall as the list needs, between 10 and 20 rows.
	need := len(f.results) + 5
	if f.query == "" {
		need += 6 // section labels and the note about encrypted files
	}
	bh := min(max(need, 10), 20, h-3)
	bx, by := (w-bw)/2, 2
	if h < 16 {
		by = 1
	}
	border := t.DimFg
	e.box(bx, by, bw, bh, border, "Open a file or tab", "", t.EditorFg)
	panel := st(t.EditorFg, t.PanelBg)
	dim := st(t.DimFg, t.PanelBg)
	maxX := bx + bw - 2

	count := strconv.Itoa(len(f.results)) + " of " + strconv.Itoa(len(f.files))
	if f.truncated {
		count += "+"
	}
	switch {
	case f.query == "":
		count = strconv.Itoa(len(f.files)) + " files · > commands"
		if f.truncated {
			count = "first " + count
		}
	case strings.HasPrefix(f.query, ">"):
		count = strconv.Itoa(len(f.results)) + " " + plural(len(f.results), "command", "commands")
	}
	x := e.text(bx+2, by+1, maxX, "› ", st(t.Accent, t.PanelBg).Bold(true))
	cx := e.text(x, by+1, maxX-textWidth(count)-2, f.query, panel.Bold(true))
	e.text(maxX-textWidth(count), by+1, maxX, count, dim)
	e.hline(bx, by+2, bw, border)

	// Rows: section labels when the query is empty, then the items.
	type row struct {
		label string
		item  int
	}
	var rows []row
	for i, it := range f.results {
		if (f.query == "" || f.query == ">") && (i == 0 || f.results[i-1].section() != it.section()) {
			rows = append(rows, row{label: it.section(), item: -1})
		}
		rows = append(rows, row{item: i})
	}
	listH := bh - 4
	if f.query == "" {
		listH -= 2 // room for the note about encrypted files
	}
	sel := 0
	for i, r := range rows {
		if r.item == f.idx {
			sel = i
		}
	}
	if sel < f.top {
		f.top = sel
	}
	if sel >= f.top+listH {
		f.top = sel - listH + 1
	}
	if f.top > 0 && f.top < len(rows) && rows[f.top].item == f.idx && rows[f.top-1].item < 0 {
		f.top-- // keep the section label above the first item visible
	}
	if len(rows) == 0 {
		msg := "No files match."
		if len(f.files) == 0 {
			msg = "No files in " + e.displayPath(e.root)
		}
		e.text(bx+3, by+3, maxX, msg, dim)
	}
	for k := 0; k < listH && f.top+k < len(rows); k++ {
		r := rows[f.top+k]
		y := by + 3 + k
		if r.item < 0 {
			e.text(bx+2, y, maxX, r.label, st(t.DimFg, t.PanelBg).Bold(true))
			continue
		}
		it := f.results[r.item]
		on := r.item == f.idx
		bg := t.PanelBg
		if on {
			bg = t.SelectBg
		}
		e.fill(bx+1, y, bw-2, st(t.EditorFg, bg))
		name := it.path
		dir := ""
		if i := strings.LastIndexByte(it.path, '/'); i >= 0 && it.cmd == nil {
			name, dir = it.path[i+1:], it.path[:i+1]
		}
		x := bx + 3
		if strings.HasSuffix(name, ".ednx") {
			x = e.text(bx+1, y, maxX, " ◆ ", st(t.Warn, bg))
		}
		baseAt := len(dir)
		for i, r := range name {
			s := st(t.EditorFg, bg)
			if it.hits[baseAt+i] {
				s = st(t.Accent, bg).Bold(true)
			}
			x = e.text(x, y, maxX-6, string(r), s)
		}
		if dir != "" {
			x += 2
			for i, r := range dir {
				s := st(t.DimFg, bg)
				if it.hits[i] {
					s = st(t.Accent, bg)
				}
				x = e.text(x, y, maxX-6, string(r), s)
			}
		}
		switch {
		case it.cmd != nil:
			if it.cmd.current != nil && it.cmd.current() {
				e.text(maxX-9, y, maxX, "● current", st(t.Accent, bg))
			} else if it.cmd.key != "" {
				e.text(maxX-textWidth(it.cmd.key), y, maxX, it.cmd.key, st(t.DimFg, bg))
			}
		case it.tab != nil && it.tab == e.currentBuffer():
			e.text(maxX-7, y, maxX, "current", st(t.DimFg, bg))
		case it.tab != nil && it.tab.IsModified():
			e.text(maxX-1, y, maxX, "●", st(t.Accent, bg))
		case it.tab == nil:
			for _, b := range e.buffers {
				if b.filename != "" && sameFile(b.filename, it.abs) {
					e.text(maxX-4, y, maxX, "open", st(t.DimFg, bg))
					break
				}
			}
		}
		item := it
		e.addHit(bx+1, bx+bw-1, y, func() { e.finderPick(item) })
	}
	if f.query == "" {
		y := by + bh - 2
		cx := e.text(bx+3, y, maxX, "◆ ", st(t.Warn, t.PanelBg))
		e.text(cx, y, maxX, "Encrypted files are never kept in the recent list.", dim)
	}
	e.screen.ShowCursor(cx, by+1)
}
