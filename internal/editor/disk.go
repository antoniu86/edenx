package editor

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"edenx.dev/eden/internal/crypto"
	"github.com/gdamore/tcell/v2"
)

// diskCheckEvery is how often eden looks for files changed by other programs.
const diskCheckEvery = 2 * time.Second

// diskTick is posted by the watcher to make the event loop check the files.
type diskTick struct{}

// diskState is what eden last saw of a buffer's file on disk.
type diskState struct {
	known   bool // the fields below describe a file that existed
	modTime time.Time
	size    int64
}

func statFile(path string) (diskState, error) {
	info, err := os.Stat(path)
	if err != nil {
		return diskState{}, err
	}
	return diskState{known: true, modTime: info.ModTime(), size: info.Size()}, nil
}

// noteDisk records the file as it is now, after opening, saving or a choice.
func (b *Buffer) noteDisk() {
	if b.filename == "" {
		return
	}
	st, err := statFile(b.filename)
	if err != nil {
		st = diskState{}
	}
	b.disk = st
	b.diskChanged, b.diskGone = false, false
}

// changedOnDisk reports whether the file differs from what eden last saw.
func (b *Buffer) changedOnDisk() (changed, gone bool) {
	if b.filename == "" || b.pendingData != nil {
		return false, false
	}
	st, err := statFile(b.filename)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, b.disk.known
	case err != nil:
		return false, false
	}
	return !b.disk.known || !st.modTime.Equal(b.disk.modTime) || st.size != b.disk.size, false
}

// watchDisk asks the event loop to check the files every diskCheckEvery,
// until done is closed.
func (e *Editor) watchDisk(done <-chan struct{}) {
	t := time.NewTicker(diskCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			e.screen.PostEvent(tcell.NewEventInterrupt(diskTick{}))
		}
	}
}

// checkDisk reloads untouched files that changed on disk, and puts a warning
// bar on edited ones.
func (e *Editor) checkDisk() {
	for _, b := range e.buffers {
		if b.diskChanged || b.diskGone {
			continue // already waiting for a choice
		}
		changed, gone := b.changedOnDisk()
		switch {
		case gone:
			b.diskGone = true
			b.modified = true // its text is no longer on disk anywhere
		case changed && !b.modified:
			if e.reloadFromDisk(b) {
				e.setStatus(filepath.Base(b.filename) + " changed on disk: reloaded · Ctrl+Z undoes")
			}
		case changed:
			b.diskChanged = true
		}
	}
}

// reloadFromDisk replaces the buffer's text with the file's, as one undo
// step. It returns false (and leaves the warning up) if the file can't be read.
func (e *Editor) reloadFromDisk(b *Buffer) bool {
	data, err := os.ReadFile(b.filename)
	if err != nil {
		e.setError("Can't reload " + filepath.Base(b.filename) + ": " + err.Error())
		b.diskChanged = true
		return false
	}
	text := string(data)
	if crypto.IsEncrypted(data) {
		plain, err := crypto.Decrypt(data, string(b.password))
		if err != nil {
			e.setError(filepath.Base(b.filename) + " changed on disk and doesn't open with your password")
			b.diskChanged = true
			return false
		}
		text = string(plain)
	}
	b.ReloadText(text)
	b.noteDisk()
	return true
}

// keepMine dismisses the warning: the next save writes your version.
func (e *Editor) keepMine(b *Buffer) {
	gone := b.diskGone
	b.noteDisk()
	if gone {
		b.modified = true
	}
}

// reloadKey is Ctrl+L: reload the file, asking first if that drops edits
// eden hasn't been warned about.
func (e *Editor) reloadKey() {
	b := e.currentBuffer()
	switch {
	case b.filename == "":
		e.setStatus("Nothing to reload: this tab has no file")
	case b.diskGone:
		e.setStatus(filepath.Base(b.filename) + " no longer exists on disk — Ctrl+S saves it again")
	case b.diskChanged || !b.modified:
		if e.reloadFromDisk(b) {
			e.setStatus("Reloaded " + filepath.Base(b.filename) + " · Ctrl+Z undoes")
		}
	default:
		d := &dialog{mode: "RELOAD", title: "Reload " + b.DisplayName() + "?", tone: toneWarn,
			text: []string{"Your edits that aren't saved will be replaced", "by the file on disk. Ctrl+Z brings them back."}}
		d.buttons = []dlgButton{
			{label: "Reload", key: "⏎", kind: btnPrimary, run: func() {
				e.closeDialog()
				e.reloadFromDisk(b)
			}},
			{label: "Cancel", key: "Esc", run: e.closeDialog},
		}
		e.openDialog(d)
	}
}

// confirmOverwriteDisk runs save, first asking when the file changed on disk
// since eden last read or wrote it.
func (e *Editor) confirmOverwriteDisk(b *Buffer, save func()) {
	if changed, _ := b.changedOnDisk(); !changed {
		save()
		return
	}
	d := &dialog{mode: "SAVE", title: b.DisplayName() + " changed on disk", tone: toneWarn,
		text: []string{"Another program changed this file since you opened it.", "Saving replaces its version with yours."}}
	d.buttons = []dlgButton{
		{label: "Save mine", key: "⏎", kind: btnPrimary, run: func() {
			e.closeDialog()
			save()
		}},
		{label: "Reload theirs", key: "R", kind: btnDanger, hotkey: 'r', run: func() {
			e.closeDialog()
			e.reloadFromDisk(b)
		}},
		{label: "Cancel", key: "Esc", run: e.closeDialog},
	}
	e.openDialog(d)
}

// drawDiskBar draws the warning bar for the current buffer on row y.
func (e *Editor) drawDiskBar(x0, y, w int) {
	t := e.theme
	b := e.currentBuffer()
	bg := t.PanelBg
	e.fill(x0, y, w-x0, st(t.EditorFg, bg))
	x := e.text(x0, y, w, "▌", st(t.Warn, bg))
	name := b.DisplayName()
	if b.diskGone {
		x = e.text(x+1, y, w, "⚠ "+name+" was deleted on disk.", st(t.Warn, bg).Bold(true))
		x = e.text(x+2, y, w, "Ctrl+S saves it again.", st(t.DimFg, bg))
		e.button(x+3, y, "Dismiss", "", btnPlain, t.Warn, func() { e.keepMine(b) })
		return
	}
	x = e.text(x+1, y, w, "⚠ "+name+" changed on disk.", st(t.Warn, bg).Bold(true))
	x = e.button(x+3, y, "Reload", "^L", btnPrimary, t.Warn, func() {
		if e.reloadFromDisk(b) {
			e.setStatus("Reloaded " + filepath.Base(b.filename) + " · Ctrl+Z undoes")
		}
	})
	e.button(x+2, y, "Keep mine", "", btnPlain, t.Warn, func() { e.keepMine(b) })
}
