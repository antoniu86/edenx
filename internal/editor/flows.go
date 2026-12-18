package editor

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"edenx.dev/eden/internal/crypto"
)

const encryptStatusRight = "AES-256-GCM · Argon2id"

// saveBuffer saves buf, asking for a name or a password when it needs one,
// then runs then (if not nil) once the file is safely written.
func (e *Editor) saveBuffer(buf *Buffer, then func()) {
	done := func() {
		if then != nil {
			then()
		}
	}
	switch {
	case buf.filename == "":
		e.saveAsDialog(buf, then)
	case buf.encrypted && len(buf.password) > 0:
		e.confirmOverwriteDisk(buf, func() {
			if e.writeEncrypted(buf, buf.password) {
				done()
			}
		})
	case buf.encrypted:
		e.passwordSteps(buf, buf.filename, "", 1, 2, "Set a password", nil, then)
	default:
		e.confirmOverwriteDisk(buf, func() {
			if e.writePlain(buf) {
				done()
			}
		})
	}
}

// saveAsDialog asks for a file name for buf. A name ending in .ednx goes on
// to the password steps.
func (e *Editor) saveAsDialog(buf *Buffer, then func()) {
	d := &dialog{mode: "SAVE", title: "Save as", hasField: true, label: "File name"}
	d.buttons = []dlgButton{
		{label: "Save", key: "⏎", kind: btnPrimary, run: func() {
			name := strings.TrimSpace(d.value)
			if name == "" {
				d.note = "Type a file name."
				return
			}
			if strings.HasSuffix(name, ".ednx") {
				e.confirmOverwrite(buf, name, func() {
					e.passwordSteps(buf, name, "", 1, 2, "Set a password", func() { e.saveAsDialog(buf, then) }, then)
				})
				return
			}
			e.confirmOverwrite(buf, name, func() {
				old := buf.filename
				buf.filename, buf.encrypted = name, false
				e.closeDialog()
				if !e.writePlain(buf) {
					buf.filename = old
					return
				}
				e.addRecent(name)
				if then != nil {
					then()
				}
			})
		}},
		{label: "Cancel", key: "Esc", run: e.closeDialog},
	}
	e.openDialog(d)
}

// confirmOverwrite runs cont, first asking before it replaces a file that
// isn't buf's own.
func (e *Editor) confirmOverwrite(buf *Buffer, name string, cont func()) {
	if _, err := os.Stat(name); err != nil || (buf.filename != "" && sameFile(buf.filename, name)) {
		cont()
		return
	}
	back := e.dlg
	d := &dialog{mode: "SAVE", title: "Replace " + filepath.Base(name) + "?", tone: toneWarn,
		text: []string{"A file with this name already exists.", "Saving will replace what it holds."}}
	d.buttons = []dlgButton{
		{label: "Replace", key: "⏎", kind: btnPrimary, run: cont},
		{label: "Back", key: "Esc", run: func() {
			if back != nil {
				e.openDialog(back)
			} else {
				e.closeDialog()
			}
		}},
	}
	e.openDialog(d)
}

// encryptFlow is Ctrl+E: save an encrypted copy (name, password, repeat),
// or change the password of a file that is already encrypted.
func (e *Editor) encryptFlow() {
	buf := e.currentBuffer()
	if buf.encrypted && buf.filename != "" {
		title := "Set a password"
		if len(buf.password) > 0 {
			title = "Change password"
		}
		e.passwordSteps(buf, buf.filename, "", 1, 2, title, nil, nil)
		return
	}

	suggested := "untitled.ednx"
	orig := ""
	if buf.filename != "" {
		suggested = strings.TrimSuffix(buf.filename, filepath.Ext(buf.filename)) + ".ednx"
		if _, err := os.Stat(buf.filename); err == nil {
			orig = buf.filename
		}
	}
	d := &dialog{mode: "ENCRYPT", title: "Save encrypted", step: 1, steps: 3, tone: toneWarn,
		hasField: true, label: "File name", value: suggested, statusRight: encryptStatusRight}
	if orig != "" {
		base := filepath.Base(orig)
		d.text = []string{"Saves an encrypted copy. " + base + " stays as it is."}
		d.check = &dlgCheck{label: "Delete " + base + " after saving"}
	}
	status := func() {
		from := "untitled"
		if buf.filename != "" {
			from = filepath.Base(buf.filename)
		}
		d.statusLeft = from + " → " + filepath.Base(withEdnx(d.value))
	}
	status()
	d.onType = status
	d.buttons = []dlgButton{
		{label: "Next", key: "⏎", kind: btnPrimary, run: func() {
			name := withEdnx(strings.TrimSpace(d.value))
			if strings.TrimSuffix(name, ".ednx") == "" {
				d.note = "Type a file name."
				return
			}
			del := ""
			if d.check != nil && d.check.on {
				del = orig
			}
			e.confirmOverwrite(buf, name, func() {
				e.passwordSteps(buf, name, del, 2, 3, "Save encrypted", func() { e.openDialog(d) }, nil)
			})
		}},
		{label: "Cancel", key: "Esc", run: e.closeDialog},
	}
	e.openDialog(d)
}

func withEdnx(name string) string {
	if name == "" || strings.HasSuffix(name, ".ednx") {
		return name
	}
	return name + ".ednx"
}

// passwordSteps asks for a password and then for it again, encrypts buf to
// target and, if deletePath is set, removes that plain file afterwards.
// back (if not nil) reopens the previous step; then runs after the save.
func (e *Editor) passwordSteps(buf *Buffer, target, deletePath string, step, steps int, title string, back func(), then func()) {
	status := filepath.Base(target)
	if buf.filename != "" && !sameFile(buf.filename, target) {
		status = filepath.Base(buf.filename) + " → " + status
	}
	first := &dialog{mode: "ENCRYPT", title: title, step: step, steps: steps, tone: toneWarn,
		hasField: true, label: "Password", hint: "Alt+V show", secret: true, meter: true,
		text:       []string{"If you lose it, the file can't be opened again."},
		statusLeft: status, statusRight: encryptStatusRight}
	cancel := dlgButton{label: "Cancel", key: "Esc", run: e.closeDialog}
	if back != nil {
		cancel = dlgButton{label: "Back", key: "Esc", run: func() { first.wipePw(); back() }}
	}
	first.buttons = []dlgButton{
		{label: "Next", key: "⏎", kind: btnPrimary, run: func() {
			if len(first.pw) == 0 {
				first.note = "Type a password."
				return
			}
			e.repeatPassword(buf, target, deletePath, first, then)
		}},
		cancel,
	}
	e.openDialog(first)
}

func (e *Editor) repeatPassword(buf *Buffer, target, deletePath string, first *dialog, then func()) {
	pw := first.pw
	d := &dialog{mode: "ENCRYPT", title: first.title, step: first.step + 1, steps: first.steps, tone: toneWarn,
		hasField: true, label: "Type the password again", hint: "Alt+V show", secret: true,
		statusLeft: first.statusLeft, statusRight: first.statusRight}
	d.onType = func() {
		if subtle.ConstantTimeCompare(d.pw, pw) == 1 {
			d.note, d.noteOK = "✓ Passwords match", true
		}
	}
	saveLabel := "Encrypt and save"
	if buf.encrypted && buf.filename != "" && sameFile(buf.filename, target) && len(buf.password) > 0 {
		saveLabel = "Change and save"
	}
	d.buttons = []dlgButton{
		{label: saveLabel, key: "⏎", kind: btnPrimary, run: func() {
			if subtle.ConstantTimeCompare(d.pw, pw) != 1 {
				d.note, d.noteOK = "The passwords don't match.", false
				return
			}
			newPw := bytes.Clone(pw)
			first.wipePw() // the repeat is wiped by closeDialog
			old, oldEnc := buf.filename, buf.encrypted
			buf.filename = target
			e.closeDialog()
			if !e.writeEncrypted(buf, newPw) {
				crypto.Wipe(newPw)
				buf.filename, buf.encrypted = old, oldEnc
				return
			}
			buf.zeroPassword()
			buf.password = newPw
			if deletePath != "" && !sameFile(deletePath, target) {
				if err := os.Remove(deletePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
					e.setError("Saved encrypted, but couldn't delete " + filepath.Base(deletePath) + ": " + err.Error())
				} else {
					e.forgetRecent(deletePath)
					e.setStatus("Saved encrypted " + filepath.Base(target) + " · deleted " + filepath.Base(deletePath))
				}
			}
			if then != nil {
				then()
			}
		}},
		{label: "Back", key: "Esc", run: func() { d.wipePw(); e.openDialog(first) }},
	}
	e.openDialog(d)
}

// showNextUnlock asks for the password of the next encrypted file waiting.
func (e *Editor) showNextUnlock() {
	for len(e.unlockQ) > 0 {
		buf := e.unlockQ[0]
		e.unlockQ = e.unlockQ[1:]
		if e.indexOf(buf) < 0 || buf.pendingData == nil {
			continue
		}
		e.activeIdx = e.indexOf(buf)
		name := filepath.Base(buf.filename)
		d := &dialog{mode: "UNLOCK", title: "Unlock " + name, tone: toneWarn,
			hasField: true, label: "Password", hint: "Alt+V show", secret: true,
			statusLeft: name, statusRight: encryptStatusRight}
		d.buttons = []dlgButton{
			{label: "Unlock", key: "⏎", kind: btnPrimary, run: func() {
				plain, err := crypto.Decrypt(buf.pendingData, d.pw)
				if err != nil {
					d.wipePw()
					d.note, d.noteOK = "Wrong password, or the file is damaged.", false
					return
				}
				buf.LoadText(string(plain))
				buf.pendingData = nil
				buf.noteDisk()
				buf.zeroPassword()
				buf.password = bytes.Clone(d.pw)
				e.closeDialog()
				e.setStatus("Unlocked " + name)
				e.showNextUnlock()
			}},
			{label: "Close file", key: "Esc", run: func() {
				if i := e.indexOf(buf); i >= 0 {
					e.removeTab(i)
				}
				e.closeDialog()
				e.showNextUnlock()
			}},
		}
		e.openDialog(d)
		return
	}
}

// closeTab closes a tab, asking first when it has unsaved changes.
func (e *Editor) closeTab(idx int) {
	buf := e.buffers[idx]
	if !buf.modified {
		e.removeTab(idx)
		return
	}
	e.activeIdx = idx
	d := &dialog{mode: "CLOSE", title: "Close " + buf.DisplayName() + "?", tone: toneWarn,
		text: []string{"It has changes that aren't saved."}}
	d.buttons = []dlgButton{
		{label: "Save", key: "⏎", kind: btnPrimary, run: func() {
			e.closeDialog()
			e.saveBuffer(buf, func() {
				if i := e.indexOf(buf); i >= 0 {
					e.removeTab(i)
				}
			})
		}},
		{label: "Don't save", key: "D", kind: btnDanger, hotkey: 'd', run: func() {
			e.closeDialog()
			if i := e.indexOf(buf); i >= 0 {
				e.removeTab(i)
			}
		}},
		{label: "Cancel", key: "Esc", run: e.closeDialog},
	}
	e.openDialog(d)
}

// tryQuit quits, asking first when files have unsaved changes.
func (e *Editor) tryQuit() {
	var unsaved []string
	for _, buf := range e.buffers {
		if buf.modified {
			unsaved = append(unsaved, buf.DisplayName())
		}
	}
	if len(unsaved) == 0 {
		e.quit = true
		return
	}
	text := []string{unsaved[0] + " has changes that aren't saved."}
	if len(unsaved) > 1 {
		text = []string{strconv.Itoa(len(unsaved)) + " files have changes that aren't saved:"}
		for i, n := range unsaved {
			if i == 5 {
				text = append(text, "  … and "+strconv.Itoa(len(unsaved)-5)+" more")
				break
			}
			text = append(text, "  ● "+n)
		}
	}
	d := &dialog{mode: "QUIT", title: "Unsaved changes", tone: toneWarn, text: text}
	d.buttons = []dlgButton{
		{label: "Save all", key: "⏎", kind: btnPrimary, run: func() {
			e.closeDialog()
			e.saveAllThen(func() { e.quit = true })
		}},
		{label: "Don't save", key: "D", kind: btnDanger, hotkey: 'd', run: func() { e.quit = true }},
		{label: "Cancel", key: "Esc", run: e.closeDialog},
	}
	e.openDialog(d)
}

// saveAllThen saves every modified buffer in turn, then runs fn. If a save
// needs a dialog and the user cancels it, fn never runs.
func (e *Editor) saveAllThen(fn func()) {
	for i, b := range e.buffers {
		if b.modified {
			e.activeIdx = i
			e.saveBuffer(b, func() { e.saveAllThen(fn) })
			return
		}
	}
	fn()
}

// goToLineDialog is Ctrl+J.
func (e *Editor) goToLineDialog() {
	buf := e.currentBuffer()
	d := &dialog{mode: "LINE", title: "Go to line", hasField: true, digits: true,
		label: "Line number, 1 to " + strconv.Itoa(buf.LineCount())}
	d.buttons = []dlgButton{
		{label: "Go", key: "⏎", kind: btnPrimary, run: func() {
			n, err := strconv.Atoi(d.value)
			if err != nil || n < 1 {
				d.note = "Type a line number."
				return
			}
			n = min(n, buf.LineCount())
			buf.ClearSelection()
			buf.ResetGoalCol()
			buf.SetCursor(n-1, 0)
			e.closeDialog()
		}},
		{label: "Cancel", key: "Esc", run: e.closeDialog},
	}
	e.openDialog(d)
}
