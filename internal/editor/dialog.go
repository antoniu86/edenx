package editor

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"edenx.dev/eden/internal/crypto"
	"github.com/gdamore/tcell/v2"
)

// Dialog tones decide the border, title and primary-button colour.
const (
	toneNormal = iota
	toneWarn   // encryption and unsaved changes
)

// dlgButton is one button. Enter runs the primary one, Esc the one whose
// key is "Esc", and a letter key runs the button with that hotkey (only in
// dialogs without a text field).
type dlgButton struct {
	label  string
	key    string // shown on the button: "⏎", "Esc", "D"
	kind   int
	hotkey rune
	run    func()
}

// dialog is a centred box with optional text, one text field, a checkbox
// and a row of buttons.
type dialog struct {
	mode        string // status-bar label: ENCRYPT, UNLOCK, SAVE, QUIT, LINE …
	title       string
	step, steps int // "step 2 of 3"; steps 0 hides it
	tone        int
	text        []string // dim lines above the field

	hasField bool
	label    string // above the field
	hint     string // right of the label, e.g. "Alt+V show"
	value    string
	secret   bool   // a password: kept in pw, never in value
	pw       []byte // the password as typed; wiped with wipePw
	reveal   bool
	digits   bool // only 0-9 may be typed
	meter    bool // password strength under the field
	note     string
	noteOK   bool // note in the "good" colour instead of the error colour

	check      *dlgCheck
	focusCheck bool

	buttons []dlgButton
	onType  func() // after the field changes

	statusLeft, statusRight string
}

type dlgCheck struct {
	label string
	on    bool
}

// openDialog shows d.
func (e *Editor) openDialog(d *dialog) {
	e.dlg = d
	e.mode = ModeDialog
}

// wipePw overwrites the dialog's password with zeros.
func (d *dialog) wipePw() {
	if d != nil {
		crypto.Wipe(d.pw)
		d.pw = d.pw[:0]
	}
}

// closeDialog closes the open dialog and returns to editing; a password
// typed into it is wiped.
func (e *Editor) closeDialog() {
	e.dlg.wipePw()
	e.dlg = nil
	if e.mode == ModeDialog {
		e.mode = ModeEdit
	}
}

func (d *dialog) primary() *dlgButton {
	for i := range d.buttons {
		if d.buttons[i].kind == btnPrimary {
			return &d.buttons[i]
		}
	}
	return nil
}

func (d *dialog) byKey(key string) *dlgButton {
	for i := range d.buttons {
		if d.buttons[i].key == key {
			return &d.buttons[i]
		}
	}
	return nil
}

func (e *Editor) handleDialogKey(ev *tcell.EventKey) {
	d := e.dlg
	if d == nil {
		e.mode = ModeEdit
		return
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		if b := d.byKey("Esc"); b != nil {
			b.run()
		} else {
			e.closeDialog()
		}
		return
	case tcell.KeyEnter:
		if b := d.primary(); b != nil {
			b.run()
		}
		return
	case tcell.KeyTab, tcell.KeyBacktab:
		if d.check != nil {
			d.focusCheck = !d.focusCheck
		}
		return
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if d.hasField && !d.focusCheck {
			if d.secret {
				_, size := utf8.DecodeLastRune(d.pw)
				crypto.Wipe(d.pw[len(d.pw)-size:])
				d.pw = d.pw[:len(d.pw)-size]
			} else {
				d.value = dropLastRune(d.value)
			}
			d.note = ""
			if d.onType != nil {
				d.onType()
			}
		}
		return
	case tcell.KeyRune:
		r := ev.Rune()
		if ev.Modifiers()&tcell.ModAlt != 0 {
			if (r == 'v' || r == 'V') && d.secret {
				d.reveal = !d.reveal
			}
			return
		}
		if d.focusCheck && d.check != nil {
			if r == ' ' {
				d.check.on = !d.check.on
			}
			return
		}
		if d.hasField {
			e.dialogType(string(r))
			return
		}
		for i := range d.buttons {
			if d.buttons[i].hotkey != 0 && unicode.ToLower(d.buttons[i].hotkey) == unicode.ToLower(r) {
				d.buttons[i].run()
				return
			}
		}
	}
}

// dialogType adds typed or pasted text to the dialog's field.
func (e *Editor) dialogType(s string) {
	d := e.dlg
	if d == nil || !d.hasField {
		return
	}
	if d.digits {
		s = strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, s)
	}
	if d.secret {
		d.pw = append(d.pw, s...)
	} else {
		d.value += s
	}
	d.note = ""
	if d.onType != nil {
		d.onType()
	}
}

// drawDialog draws the open dialog in the middle of the screen.
func (e *Editor) drawDialog(w, h int) {
	d := e.dlg
	t := e.theme
	tone := t.Accent
	if d.tone == toneWarn {
		tone = t.Warn
	}
	bw := min(58, w-2)
	inner := bw - 6

	// Count the rows first so the box can be centred.
	rows := 1 // blank row under the top border
	if d.steps > 0 {
		rows = 2
	}
	rows += len(d.text)
	if len(d.text) > 0 && d.hasField {
		rows++
	}
	if d.hasField {
		rows += 2
	}
	if d.meter {
		rows++
	}
	if d.note != "" || d.meter || d.hasField {
		rows++
	}
	if d.check != nil {
		rows += 2
	}
	rows += 2 // blank + buttons
	bh := rows + 2
	bx := (w - bw) / 2
	// Every dialog starts on the same row, so steps don't jump around.
	by := max(1, (h-18)/2)
	if by+bh > h-1 {
		by = max(1, h-1-bh)
	}

	extra := ""
	if d.steps > 0 {
		extra = "· step " + strconv.Itoa(d.step) + " of " + strconv.Itoa(d.steps)
	}
	e.box(bx, by, bw, bh, tone, d.title, extra, tone)
	panel := st(t.EditorFg, t.PanelBg)
	dim := st(t.DimFg, t.PanelBg)
	x, y := bx+3, by+1
	maxX := bx + bw - 2

	if d.steps > 0 {
		seg := (inner - (d.steps - 1)) / d.steps
		cx := x
		for i := 1; i <= d.steps; i++ {
			ch, col := "─", t.DimFg
			if i <= d.step {
				ch, col = "━", tone
			}
			cx = e.text(cx, y, maxX, strings.Repeat(ch, seg), st(col, t.PanelBg)) + 1
		}
		y++
	}
	y++
	for _, line := range d.text {
		e.text(x, y, maxX, line, dim)
		y++
	}
	if len(d.text) > 0 && d.hasField {
		y++
	}
	cursorX, cursorY := -1, -1
	if d.hasField {
		e.text(x, y, maxX, d.label, dim)
		if d.hint != "" {
			e.text(x+inner-textWidth(d.hint), y, maxX, d.hint, dim)
		}
		y++
		shown := d.value
		if d.secret {
			shown = strings.Repeat("•", utf8.RuneCount(d.pw))
			if d.reveal {
				shown = string(d.pw) // only while you ask to see it
			}
		}
		cursorX, cursorY = e.field(x, y, inner, shown), y
		y++
	}
	if d.meter {
		score, word := passwordStrength(d.pw)
		col := t.Danger
		switch {
		case score >= 0.75:
			col = t.Ok
		case score >= 0.5:
			col = t.Accent
		case score >= 0.3:
			col = t.Warn
		}
		barW := inner - 11
		full := int(math.Round(score * float64(barW)))
		if len(d.pw) == 0 {
			full, word = 0, ""
		}
		cx := e.text(x, y, x+barW, strings.Repeat("█", full), st(col, t.PanelBg))
		e.text(cx, y, x+barW, strings.Repeat("█", barW-full), st(t.FieldBg, t.PanelBg))
		e.text(x+barW+2, y, maxX, word, st(col, t.PanelBg).Bold(true))
		y++
	}
	if d.note != "" || d.meter || d.hasField {
		if d.note != "" {
			col := t.Danger
			if d.noteOK {
				col = t.Ok
			}
			e.text(x, y, maxX, d.note, st(col, t.PanelBg).Bold(true))
		}
		y++
	}
	if d.check != nil {
		y++
		box := "[ ] "
		if d.check.on {
			box = "[x] "
		}
		bs := panel.Bold(true)
		if d.focusCheck {
			bs = st(t.OnColor, tone).Bold(true)
		}
		cx := e.text(x, y, maxX, box, bs)
		e.text(cx, y, maxX, d.check.label, dim)
		c := d.check
		e.addHit(x, maxX, y, func() { c.on = !c.on })
		y++
	}
	y++
	cx := x
	for _, b := range d.buttons {
		cx = e.button(cx, y, b.label, b.key, b.kind, tone, b.run) + 3
	}
	if cursorX >= 0 && !d.focusCheck {
		e.screen.ShowCursor(cursorX, cursorY)
	}
}

// passwordStrength gives a rough 0–1 score and a word for it, from the
// password's length and the kinds of characters it uses.
func passwordStrength(pw []byte) (float64, string) {
	var lower, upper, digit, symbol, other bool
	seen := map[rune]bool{}
	for i := 0; i < len(pw); {
		r, size := utf8.DecodeRune(pw[i:])
		i += size
		seen[r] = true
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		case r < 128:
			symbol = true
		default:
			other = true
		}
	}
	pool := 0
	for _, p := range []struct {
		on bool
		n  int
	}{{lower, 26}, {upper, 26}, {digit, 10}, {symbol, 33}, {other, 100}} {
		if p.on {
			pool += p.n
		}
	}
	n := utf8.RuneCount(pw)
	if n == 0 || pool == 0 {
		return 0, "too short"
	}
	// Repeated characters add little: only distinct ones count in full.
	effective := float64(len(seen)) + float64(n-len(seen))*0.3
	bits := effective * math.Log2(float64(pool))
	score := math.Min(bits/90, 1)
	switch {
	case n < 8:
		return math.Min(score, 0.25), "too short"
	case bits < 45:
		return score, "weak"
	case bits < 65:
		return score, "fair"
	case bits < 85:
		return score, "good"
	}
	return score, "strong"
}
