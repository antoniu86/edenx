package editor

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

func (e *Editor) handleKey(ev *tcell.EventKey) {
	if e.pasting {
		switch ev.Key() {
		case tcell.KeyRune:
			e.pasteBuf.WriteRune(ev.Rune())
		case tcell.KeyEnter, tcell.KeyCtrlJ:
			e.pasteBuf.WriteByte('\n')
		case tcell.KeyTab:
			e.pasteBuf.WriteByte('\t')
		}
		return
	}
	e.statusMsg = "" // clear transient status on any keypress
	switch e.mode {
	case ModeEdit:
		e.handleEditKey(ev)
	case ModeFind:
		e.handleFindKey(ev)
	case ModeDialog:
		e.handleDialogKey(ev)
	case ModeFinder:
		e.handleFinderKey(ev)
	case ModeSidebar:
		e.handleSidebarKey(ev)
	case ModeHelp:
		e.handleHelpKey(ev)
	}
}

func (e *Editor) handleEditKey(ev *tcell.EventKey) {
	buf := e.currentBuffer()
	shift := ev.Modifiers()&tcell.ModShift != 0
	alt := ev.Modifiers()&tcell.ModAlt != 0
	ctrl := ev.Modifiers()&tcell.ModCtrl != 0

	// In read-only mode block all mutating keys before anything else.
	if buf.IsReadOnly() {
		k := ev.Key()
		isMutating := (k == tcell.KeyRune && !alt) || k == tcell.KeyEnter ||
			k == tcell.KeyBackspace || k == tcell.KeyBackspace2 ||
			k == tcell.KeyDelete || k == tcell.KeyTab ||
			k == tcell.KeyCtrlS || k == tcell.KeyCtrlE ||
			k == tcell.KeyCtrlZ || k == tcell.KeyCtrlY ||
			k == tcell.KeyCtrlX || k == tcell.KeyCtrlV ||
			k == tcell.KeyCtrlD || k == tcell.KeyCtrlK ||
			(alt && (k == tcell.KeyUp || k == tcell.KeyDown))
		if isMutating {
			e.setStatus("Read-only — F3 to edit")
			return
		}
	}

	// Up/Down keep the column they started from; anything else forgets it.
	switch ev.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn:
	default:
		buf.ResetGoalCol()
	}

	// moveFn handles shift-selection: anchor on first shift+move, clear on plain move.
	moveFn := func(move func()) {
		if shift {
			if !buf.selActive {
				buf.StartSelection()
			}
		} else {
			buf.ClearSelection()
		}
		move()
	}
	_, h := e.screen.Size()

	switch ev.Key() {
	case tcell.KeyRune:
		if alt {
			return
		}
		buf.InsertChar(ev.Rune())

	case tcell.KeyEnter:
		buf.InsertNewline()

	case tcell.KeyBackspace, tcell.KeyBackspace2:
		buf.Backspace()

	case tcell.KeyDelete:
		buf.Delete()

	case tcell.KeyTab:
		if e.cfg.ExpandTabs {
			buf.InsertText(strings.Repeat(" ", e.cfg.TabWidthOrDefault()))
		} else {
			buf.InsertChar('\t')
		}

	case tcell.KeyEscape:
		buf.ClearSelection()

	case tcell.KeyUp:
		if alt {
			buf.ClearSelection()
			buf.MoveLineUp()
			return
		}
		moveFn(buf.MoveUp)
	case tcell.KeyDown:
		if alt {
			buf.ClearSelection()
			buf.MoveLineDown()
			return
		}
		moveFn(buf.MoveDown)

	case tcell.KeyLeft:
		if alt {
			e.prevTab()
			return
		}
		if ctrl {
			moveFn(buf.MoveWordLeft)
			return
		}
		moveFn(buf.MoveLeft)

	case tcell.KeyRight:
		if alt {
			e.nextTab()
			return
		}
		if ctrl {
			moveFn(buf.MoveWordRight)
			return
		}
		moveFn(buf.MoveRight)

	case tcell.KeyHome:
		moveFn(buf.MoveHome)
	case tcell.KeyEnd:
		moveFn(buf.MoveEnd)
	case tcell.KeyPgUp:
		moveFn(func() { buf.PageUp(h - 2) })
	case tcell.KeyPgDn:
		moveFn(func() { buf.PageDown(h - 2) })

	case tcell.KeyCtrlS:
		e.saveBuffer(buf, nil)
	case tcell.KeyCtrlE:
		e.encryptFlow()
	case tcell.KeyCtrlQ:
		e.tryQuit()

	case tcell.KeyCtrlZ:
		if !buf.Undo() {
			e.setStatus("Nothing to undo")
		}
	case tcell.KeyCtrlY:
		if !buf.Redo() {
			e.setStatus("Nothing to redo")
		}

	case tcell.KeyCtrlA:
		buf.SelectAll()
	case tcell.KeyCtrlC:
		if text := buf.SelectedText(); text != "" {
			e.copy(text)
			e.setStatus("Copied")
		}
	case tcell.KeyCtrlX:
		if text := buf.SelectedText(); text != "" {
			e.copy(text)
			buf.DeleteSelection()
			e.setStatus("Cut")
		}
	case tcell.KeyCtrlV:
		if text := e.paste(); text != "" {
			buf.InsertText(text)
		}

	case tcell.KeyCtrlF:
		e.openFind(false)
	case tcell.KeyCtrlR:
		e.openFind(true)
	case tcell.KeyCtrlP:
		e.openFinder()
	case tcell.KeyCtrlB:
		if e.side.open && e.sideVisible(e.screenWidth()) {
			e.mode = ModeSidebar // the list is showing: give it the keyboard
			return
		}
		e.toggleSidebar()
	case tcell.KeyCtrlT, tcell.KeyCtrlN:
		e.newTab()
	case tcell.KeyCtrlW:
		e.closeTab(e.activeIdx)
	case tcell.KeyCtrlJ:
		e.goToLineDialog()
	case tcell.KeyCtrlL:
		e.reloadKey()

	case tcell.KeyF1:
		e.helpScroll = 0
		e.mode = ModeHelp
	case tcell.KeyF2:
		e.cycleTheme()
	case tcell.KeyF3:
		e.toggleReadOnly()

	case tcell.KeyCtrlD:
		buf.ClearSelection()
		buf.DuplicateLine()
	case tcell.KeyCtrlK:
		buf.ClearSelection()
		buf.DeleteToEndOfLine()
	}
}

func (e *Editor) screenWidth() int {
	w, _ := e.screen.Size()
	return w
}

func (e *Editor) handleHelpKey(ev *tcell.EventKey) {
	switch ev.Key() {
	case tcell.KeyUp:
		e.helpScroll--
	case tcell.KeyDown:
		e.helpScroll++
	case tcell.KeyPgUp:
		e.helpScroll -= 10
	case tcell.KeyPgDn:
		e.helpScroll += 10
	default:
		e.mode = ModeEdit // any other key closes the overlay
	}
}

func (e *Editor) prevTab() {
	e.activeIdx = (e.activeIdx - 1 + len(e.buffers)) % len(e.buffers)
}

func (e *Editor) nextTab() {
	e.activeIdx = (e.activeIdx + 1) % len(e.buffers)
}

// --- Bracketed paste ---

// handlePaste collects the keys of a terminal paste and inserts them as text
// in one go: no auto-indent, one undo step.
func (e *Editor) handlePaste(ev *tcell.EventPaste) {
	if ev.Start() {
		e.pasting = true
		e.pasteBuf.Reset()
		return
	}
	e.pasting = false
	text := e.pasteBuf.String()
	e.pasteBuf.Reset()
	if text != "" {
		e.insertPasted(text)
	}
}

// insertPasted puts pasted text where the user is typing: the buffer, the
// find box, the file finder or a dialog's field (one line only there).
func (e *Editor) insertPasted(text string) {
	e.statusMsg = ""
	oneLine := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
	switch e.mode {
	case ModeEdit:
		buf := e.currentBuffer()
		if buf.IsReadOnly() {
			e.setStatus("Read-only — F3 to edit")
			return
		}
		buf.ResetGoalCol()
		buf.InsertText(text)
	case ModeFind:
		e.findType(oneLine)
	case ModeFinder:
		e.finder.query += strings.TrimSpace(oneLine)
		e.refilter()
	case ModeDialog:
		if e.dlg != nil && e.dlg.secret {
			e.dialogType(strings.TrimRight(text, "\r\n"))
		} else {
			e.dialogType(strings.TrimSpace(oneLine))
		}
	}
}
