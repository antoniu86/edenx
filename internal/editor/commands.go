package editor

import (
	"sort"
	"strings"
)

// command is one entry of Ctrl+P's command list (type > to see it).
type command struct {
	name    string
	key     string      // shown on the right; "" when it has no key
	current func() bool // marks the choice in force (a theme, line endings)
	run     func()
}

// commands lists what Ctrl+P > offers, in the order shown before typing.
func (e *Editor) commands() []command {
	buf := e.currentBuffer()
	list := []command{
		{name: "Save", key: "Ctrl+S", run: func() { e.saveBuffer(e.currentBuffer(), nil) }},
		{name: "Save as…", run: func() { e.saveAsDialog(e.currentBuffer(), nil) }},
		{name: "Save encrypted / change password", key: "Ctrl+E", run: e.encryptFlow},
		{name: "Reload from disk", key: "Ctrl+L", run: e.reloadKey},
		{name: "New tab", key: "Ctrl+T", run: e.newTab},
		{name: "Close tab", key: "Ctrl+W", run: func() { e.closeTab(e.activeIdx) }},
		{name: "Find", key: "Ctrl+F", run: func() { e.openFind(false) }},
		{name: "Find and replace", key: "Ctrl+R", run: func() { e.openFind(true) }},
		{name: "Go to line", key: "Ctrl+J", run: e.goToLineDialog},
		{name: "File list", key: "Ctrl+B", run: e.toggleSidebar},
		{name: "Read-only on / off", key: "F3", run: e.toggleReadOnly},
		{name: "Line endings: LF", current: func() bool { return !buf.crlf }, run: func() {
			e.currentBuffer().SetLineEndings(false)
			e.setStatus("Line endings: LF from the next save")
		}},
		{name: "Line endings: CRLF (Windows)", current: func() bool { return buf.crlf }, run: func() {
			e.currentBuffer().SetLineEndings(true)
			e.setStatus("Line endings: CRLF from the next save")
		}},
		{name: "Next theme", key: "F2", run: e.cycleTheme},
	}
	for _, name := range ThemeOrder {
		name := name
		list = append(list, command{
			name:    "Theme: " + name,
			current: func() bool { return e.cfg.Theme == name },
			run:     func() { e.setTheme(name) },
		})
	}
	list = append(list,
		command{name: "Keys", key: "F1", run: func() { e.helpScroll = 0; e.mode = ModeHelp }},
		command{name: "Quit", key: "Ctrl+Q", run: e.tryQuit},
	)
	return list
}

// setTheme switches to a theme by name and remembers it.
func (e *Editor) setTheme(name string) {
	e.cfg.Theme = name
	e.theme = GetTheme(name)
	_ = e.cfg.Save()
	e.setStatus("Theme: " + name)
}

// commandResults fills the finder with the commands matching q.
func (e *Editor) commandResults(q string) {
	f := e.finder
	q = strings.TrimSpace(q)
	for _, c := range e.commands() {
		c := c
		if q == "" {
			f.results = append(f.results, finderItem{path: c.name, cmd: &c})
			continue
		}
		if score, hits, ok := subsequence(q, c.name, 0); ok {
			f.results = append(f.results, finderItem{path: c.name, cmd: &c, hits: hits, score: score})
		}
	}
	if q != "" {
		sort.SliceStable(f.results, func(i, j int) bool { return f.results[i].score > f.results[j].score })
	}
}
