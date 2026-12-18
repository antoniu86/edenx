package editor

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

// hit is a clickable area of the screen, recorded while drawing.
type hit struct {
	x0, x1, y int // columns [x0, x1) on row y
	run       func()
}

func (e *Editor) addHit(x0, x1, y int, run func()) {
	e.hits = append(e.hits, hit{x0, x1, y, run})
}

// st builds a style from a foreground and background colour.
func st(fg, bg tcell.Color) tcell.Style {
	return tcell.StyleDefault.Foreground(fg).Background(bg)
}

// fill paints w columns of row y with spaces in style s.
func (e *Editor) fill(x, y, w int, s tcell.Style) {
	for i := 0; i < w; i++ {
		e.screen.SetContent(x+i, y, ' ', nil, s)
	}
}

// text draws s at (x, y), clipped before maxX; returns the next column.
func (e *Editor) text(x, y, maxX int, s string, style tcell.Style) int {
	return drawText(e.screen, x, y, maxX, s, style)
}

// box draws a rounded frame filled with the panel colour. title (if any)
// sits in the top border; extra is drawn after it in a dimmer colour.
func (e *Editor) box(x, y, w, h int, border tcell.Color, title, extra string, titleFg tcell.Color) {
	t := e.theme
	bs := st(border, t.PanelBg)
	in := st(t.EditorFg, t.PanelBg)
	e.screen.SetContent(x, y, '╭', nil, bs)
	e.screen.SetContent(x+w-1, y, '╮', nil, bs)
	e.screen.SetContent(x, y+h-1, '╰', nil, bs)
	e.screen.SetContent(x+w-1, y+h-1, '╯', nil, bs)
	for i := 1; i < w-1; i++ {
		e.screen.SetContent(x+i, y, '─', nil, bs)
		e.screen.SetContent(x+i, y+h-1, '─', nil, bs)
	}
	for r := 1; r < h-1; r++ {
		e.screen.SetContent(x, y+r, '│', nil, bs)
		e.fill(x+1, y+r, w-2, in)
		e.screen.SetContent(x+w-1, y+r, '│', nil, bs)
	}
	if title != "" {
		cx := e.text(x+2, y, x+w-2, " "+title+" ", st(titleFg, t.PanelBg).Bold(true))
		if extra != "" {
			e.text(cx, y, x+w-2, extra+" ", st(t.DimFg, t.PanelBg))
		}
	}
}

// hline draws a separator across a box at row y.
func (e *Editor) hline(x, y, w int, border tcell.Color) {
	bs := st(border, e.theme.PanelBg)
	e.screen.SetContent(x, y, '├', nil, bs)
	for i := 1; i < w-1; i++ {
		e.screen.SetContent(x+i, y, '─', nil, bs)
	}
	e.screen.SetContent(x+w-1, y, '┤', nil, bs)
}

// fieldStyle is the look of a text field.
func (e *Editor) fieldStyle() tcell.Style {
	s := st(e.theme.EditorFg, e.theme.FieldBg)
	if e.theme.FieldUnder {
		s = s.Underline(true)
	}
	return s
}

// field draws a one-line text field of width w showing value (its end, if
// it is too long) and returns the column right after the text, for the cursor.
func (e *Editor) field(x, y, w int, value string) int {
	fs := e.fieldStyle()
	e.fill(x, y, w, fs)
	room := w - 2
	for textWidth(value) > room && value != "" {
		_, size := utf8.DecodeRuneInString(value)
		value = value[size:]
	}
	return e.text(x+1, y, x+w-1, value, fs)
}

// Button kinds.
const (
	btnPlain = iota
	btnPrimary
	btnDanger
)

// button draws a button such as " Next ⏎ " and makes it clickable; returns
// the column after it.
func (e *Editor) button(x, y int, label, key string, kind int, tone tcell.Color, run func()) int {
	t := e.theme
	s := " " + label
	if key != "" {
		s += "  " + key
	}
	s += " "
	var style tcell.Style
	switch kind {
	case btnPrimary:
		style = st(t.OnColor, tone).Bold(true)
	case btnDanger:
		style = st(t.Danger, t.FieldBg).Bold(true)
	default:
		style = st(t.EditorFg, t.FieldBg)
	}
	if t.FieldUnder && kind != btnPrimary {
		style = style.Reverse(true)
	}
	end := e.text(x, y, x+textWidth(s), s, style)
	if run != nil {
		e.addHit(x, end, y, run)
	}
	return end
}

// dimScreen fades everything drawn so far, so an open dialog stands out.
func (e *Editor) dimScreen() {
	w, h := e.screen.Size()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mainc, combc, style, _ := e.screen.GetContent(x, y)
			_, bg, _ := style.Decompose()
			e.screen.SetContent(x, y, mainc, combc, tcell.StyleDefault.Foreground(e.theme.DimFg).Background(bg))
		}
	}
}

// keyHint is one "key label" pair shown in the status bar.
type keyHint struct{ key, label string }

// truncateMiddle shortens s to fit w columns by cutting from its middle, so
// the end of a name (and its extension) stays visible: "antoniu_t…a_13.py".
func truncateMiddle(s string, w int) string {
	if textWidth(s) <= w {
		return s
	}
	if w <= 4 {
		return truncate(s, w)
	}
	r := []rune(s)
	tailW := (w - 1) / 2
	if ext := strings.LastIndexByte(s, '.'); ext > 0 {
		tailW = max(tailW, min(len([]rune(s[ext:]))+2, w-3))
	}
	tail := []rune{}
	for i := len(r) - 1; i >= 0 && textWidth(string(append([]rune{r[i]}, tail...))) <= tailW; i-- {
		tail = append([]rune{r[i]}, tail...)
	}
	head := []rune{}
	for _, c := range r {
		if textWidth(string(append(head, c)))+1+textWidth(string(tail)) > w {
			break
		}
		head = append(head, c)
	}
	return string(head) + "…" + string(tail)
}

// truncate shortens s to fit w columns, ending with "…" when cut.
func truncate(s string, w int) string {
	if textWidth(s) <= w {
		return s
	}
	if w <= 1 {
		return strings.Repeat("…", max(w, 0))
	}
	out := []rune{}
	for _, r := range s {
		if textWidth(string(append(out, r)))+1 > w {
			break
		}
		out = append(out, r)
	}
	return string(out) + "…"
}
