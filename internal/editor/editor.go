package editor

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"edenx.dev/eden/internal/config"
	"edenx.dev/eden/internal/crypto"
	"github.com/gdamore/tcell/v2"
)

// Version is shown in the help overlay; main sets it from the build.
var Version = "dev"

// Mode is what the keyboard is talking to.
type Mode int

const (
	ModeEdit    Mode = iota
	ModeFind         // find box (and replace row) at the top right
	ModeDialog       // a dialog: save, encrypt, unlock, unsaved changes, go to line
	ModeFinder       // Ctrl+P: open a file by name
	ModeSidebar      // Ctrl+B: the file list has the keyboard
	ModeHelp         // F1: keys
)

// Editor is the top-level application struct.
type Editor struct {
	screen tcell.Screen
	cfg    *config.Config
	theme  Theme
	root   string // folder the file finder and sidebar start from

	buffers   []*Buffer
	activeIdx int
	curBuf    *Buffer // the tab shown in the last frame
	prevBuf   *Buffer // the tab shown before it (Ctrl+P starts on it)

	mode Mode

	// Find / replace
	searchTerm      string
	replaceTerm     string
	matches         []Match
	matchIdx        int
	caseInsensitive bool
	regexMode       bool
	searchRegex     *regexp.Regexp // compiled regex when regexMode is active
	wrapped         bool
	replaceOpen     bool // the "With" row is shown
	searchField     int  // 0 = find field, 1 = replace field
	findFresh       bool // the next character typed replaces the old term
	findOrigin      Pos  // where the cursor was when the box opened

	dlg      *dialog   // open dialog (ModeDialog)
	unlockQ  []*Buffer // encrypted files waiting for their password
	finder   *finder   // open file finder (ModeFinder)
	side     sidebar
	recent   []string // recently opened plain files, newest first
	hits     []hit    // clickable areas of the last frame
	mouseBtn tcell.ButtonMask
	dragSide bool // the file list's border is being dragged

	// Double and triple clicks.
	lastClick          time.Time
	lastClickPos       Pos
	clickUnit          int
	clickFrom, clickTo Pos           // what the double/triple click selected
	diskDone           chan struct{} // stops the watcher for files changed on disk

	// Help overlay scroll
	helpScroll int

	// Clipboard
	clipboard string

	// Bracketed paste: keys arriving between paste start and end are text.
	pasting  bool
	pasteBuf strings.Builder

	// Status bar message
	statusMsg   string
	statusError bool

	quit bool
}

// New creates and initialises the Editor on the terminal.
func New(cfg *config.Config) (*Editor, error) {
	screen, err := tcell.NewScreen()
	if err != nil {
		return nil, err
	}
	return newWithScreen(cfg, screen)
}

// newWithScreen creates the Editor on the given screen (tests use a simulated one).
func newWithScreen(cfg *config.Config, screen tcell.Screen) (*Editor, error) {
	if err := screen.Init(); err != nil {
		return nil, err
	}
	screen.EnableMouse()
	screen.EnablePaste()
	root, err := os.Getwd()
	if err != nil {
		root = "/"
	}
	e := &Editor{
		screen:          screen,
		cfg:             cfg,
		theme:           GetTheme(cfg.Theme),
		root:            root,
		buffers:         []*Buffer{NewBuffer()},
		caseInsensitive: true,
		recent:          loadRecent(),
	}
	return e, nil
}

// Close shuts down the terminal screen and zeros all cached passwords.
func (e *Editor) Close() {
	if e.diskDone != nil {
		close(e.diskDone)
		e.diskDone = nil
	}
	for _, buf := range e.buffers {
		buf.zeroPassword()
	}
	e.dlg.wipePw()
	if e.screen != nil {
		e.screen.Fini()
		e.screen = nil // Close may be called again
	}
}

// Run is the main event loop.
func (e *Editor) Run() error {
	e.diskDone = make(chan struct{})
	go e.watchDisk(e.diskDone)
	for !e.quit {
		e.draw()
		ev := e.screen.PollEvent()
		switch ev := ev.(type) {
		case *tcell.EventResize:
			e.screen.Sync()
		case *tcell.EventKey:
			e.handleKey(ev)
		case *tcell.EventMouse:
			e.handleMouse(ev)
		case *tcell.EventPaste:
			e.handlePaste(ev)
		case *tcell.EventInterrupt:
			if _, ok := ev.Data().(diskTick); ok {
				e.checkDisk()
			}
		}
	}
	return nil
}

// NewEmptyBuffer adds or reuses an empty unnamed buffer.
func (e *Editor) NewEmptyBuffer() {
	if !e.currentBuffer().isPristine() {
		e.newTab()
	}
}

// isPristine reports whether the buffer is an untouched empty [untitled].
func (b *Buffer) isPristine() bool {
	return !b.modified && b.filename == "" && len(b.lines) == 1 && b.lines[0] == ""
}

// OpenFile opens a path into a buffer (reuses pristine current buf or creates new tab).
// A path that doesn't exist yet opens an empty buffer that saves to it.
// A file that is already open is shown instead of opened twice.
func (e *Editor) OpenFile(path string) error {
	for i, b := range e.buffers {
		if b.filename != "" && sameFile(b.filename, path) {
			e.activeIdx = i
			return nil
		}
	}
	data, err := os.ReadFile(path)
	isNew := errors.Is(err, fs.ErrNotExist)
	if err != nil && !isNew {
		return fmt.Errorf("cannot open %s: %w", path, err)
	}

	buf := e.currentBuffer()
	if !buf.isPristine() {
		buf = NewBuffer()
		e.buffers = append(e.buffers, buf)
		e.activeIdx = len(e.buffers) - 1
	}

	if isNew {
		buf.SetContent("")
		buf.filename = path
		buf.encrypted = strings.HasSuffix(path, ".ednx")
		e.setStatus("New file: " + filepath.Base(path))
		return nil
	}

	if crypto.IsEncrypted(data) {
		buf.filename = path
		buf.encrypted = true
		buf.pendingData = data
		e.unlockQ = append(e.unlockQ, buf)
		if e.dlg == nil {
			e.showNextUnlock()
		}
		return nil
	}

	buf.LoadText(string(data))
	buf.filename = path
	buf.modified = false
	buf.noteDisk()
	e.addRecent(path)
	return nil
}

// sameFile reports whether two paths name the same file.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	absA, _ := filepath.Abs(a)
	absB, _ := filepath.Abs(b)
	return absA == absB
}

// --- Internal helpers ---

func (e *Editor) currentBuffer() *Buffer {
	return e.buffers[e.activeIdx]
}

func (e *Editor) newTab() {
	e.buffers = append(e.buffers, NewBuffer())
	e.activeIdx = len(e.buffers) - 1
}

func (e *Editor) removeTab(idx int) {
	e.buffers[idx].zeroPassword()
	if len(e.buffers) == 1 {
		e.buffers[0] = NewBuffer()
		return
	}
	e.buffers = append(e.buffers[:idx], e.buffers[idx+1:]...)
	if e.activeIdx >= len(e.buffers) {
		e.activeIdx = len(e.buffers) - 1
	} else if e.activeIdx > idx {
		e.activeIdx--
	}
}

func (e *Editor) indexOf(buf *Buffer) int {
	for i, b := range e.buffers {
		if b == buf {
			return i
		}
	}
	return -1
}

func (e *Editor) writePlain(buf *Buffer) bool {
	if err := writeFileAtomic(buf.filename, []byte(buf.FileContent()), 0644, 0777); err != nil {
		e.setError("Save failed: " + err.Error())
		return false
	}
	buf.MarkSaved()
	buf.noteDisk()
	e.setStatus("Saved " + filepath.Base(buf.filename))
	return true
}

func (e *Editor) writeEncrypted(buf *Buffer, password []byte) bool {
	enc, err := crypto.Encrypt([]byte(buf.FileContent()), password)
	if err != nil {
		e.setError("Encryption failed: " + err.Error())
		return false
	}
	if err := writeFileAtomic(buf.filename, enc, 0600, 0600); err != nil { // never readable by others
		e.setError("Save failed: " + err.Error())
		return false
	}
	buf.MarkSaved()
	buf.noteDisk()
	buf.encrypted = true
	e.setStatus("Saved encrypted " + filepath.Base(buf.filename))
	return true
}

// --- Read-only ---

// MarkAllReadOnly sets every open buffer to read-only (used for the -r flag).
func (e *Editor) MarkAllReadOnly() {
	for _, buf := range e.buffers {
		buf.readonly = true
	}
}

func (e *Editor) toggleReadOnly() {
	buf := e.currentBuffer()
	buf.readonly = !buf.readonly
	if buf.readonly {
		e.setStatus("Read-only on")
	} else {
		e.setStatus("Read-only off")
	}
}

// --- Theme ---

func (e *Editor) cycleTheme() {
	e.cfg.Theme = NextTheme(e.cfg.Theme)
	e.theme = GetTheme(e.cfg.Theme)
	_ = e.cfg.Save()
	e.setStatus("Theme: " + e.cfg.Theme)
}

// --- Status ---

func (e *Editor) setStatus(msg string) {
	e.statusMsg = msg
	e.statusError = false
}

func (e *Editor) setError(msg string) {
	e.statusMsg = msg
	e.statusError = true
}
