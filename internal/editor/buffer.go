package editor

import (
	"path/filepath"

	"edenx.dev/eden/internal/crypto"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Pos is a (row, col) position in a buffer. Col is a byte offset into the
// line and always sits on a UTF-8 character boundary.
type Pos struct {
	Row, Col int
}

func posLess(a, b Pos) bool {
	return a.Row < b.Row || (a.Row == b.Row && a.Col < b.Col)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// edit is one primitive change: at start, oldText was replaced by newText.
type edit struct {
	start   Pos
	oldText string
	newText string
}

// editKind decides which consecutive edits share one undo step.
type editKind int

const (
	kindOther   editKind = iota // never merged with its neighbours
	kindType                    // typed characters
	kindDelBack                 // Backspace
	kindDelFwd                  // Delete
)

// undoGroup is one undo step: the edits it made and the cursor around them.
type undoGroup struct {
	edits         []edit
	before, after Pos
	kind          editKind
}

const maxUndoGroups = 10000

// Buffer holds the editable state of a single open document.
type Buffer struct {
	filename    string
	lines       []string
	cursor      Pos
	topLine     int // first visible row (scroll offset)
	modified    bool
	encrypted   bool
	readonly    bool
	crlf        bool   // the file uses Windows line endings; saved back with them
	password    []byte // cached after first successful decrypt/encrypt; zeroed on close
	pendingData []byte // raw .ednx bytes pending decryption

	// What eden last saw of the file on disk, and warnings about it.
	disk        diskState
	diskChanged bool // changed by another program while edited here
	diskGone    bool // deleted by another program

	// goalCol is the character column that Up/Down try to keep; -1 when unset.
	goalCol int

	// Selection
	selActive bool
	selAnchor Pos

	// Undo / Redo
	undo       []*undoGroup
	redo       []*undoGroup
	open       *undoGroup // group the current operation records into
	lastTyped  rune       // last rune typed, to end a typing group at a word
	savedDepth int        // len(undo) at the last save; -1 when unreachable
}

// NewBuffer returns a Buffer with a single empty line.
func NewBuffer() *Buffer {
	return &Buffer{lines: []string{""}, goalCol: -1}
}

// --- Read-only accessors used by render.go ---

func (b *Buffer) IsModified() bool   { return b.modified }
func (b *Buffer) IsEncrypted() bool  { return b.encrypted }
func (b *Buffer) IsReadOnly() bool   { return b.readonly }
func (b *Buffer) SetReadOnly(v bool) { b.readonly = v }

func (b *Buffer) DisplayName() string {
	if b.filename == "" {
		return "[untitled]"
	}
	return filepath.Base(b.filename)
}

func (b *Buffer) TabLabel() string {
	name := b.DisplayName()
	if b.encrypted {
		name = "[enc] " + name
	}
	if b.modified {
		name += " +"
	}
	return name
}

func (b *Buffer) LineCount() int { return len(b.lines) }

func (b *Buffer) Line(row int) string {
	if row < 0 || row >= len(b.lines) {
		return ""
	}
	return b.lines[row]
}

// CursorCharCol returns the cursor's 0-based column counted in characters.
func (b *Buffer) CursorCharCol() int {
	return utf8.RuneCountInString(b.lines[b.cursor.Row][:b.cursor.Col])
}

// IsSelected reports whether (row, col) falls within the active selection.
func (b *Buffer) IsSelected(row, col int) bool {
	if !b.selActive {
		return false
	}
	p := Pos{row, col}
	start, end := b.selAnchor, b.cursor
	if posLess(end, start) {
		start, end = end, start
	}
	return !posLess(p, start) && posLess(p, end)
}

// cursorVisualCol returns the cursor's screen column within its line.
func (b *Buffer) cursorVisualCol(tabWidth int) int {
	return lineWidth(b.lines[b.cursor.Row][:b.cursor.Col], tabWidth)
}

// lineRows returns how many screen rows line r takes.
func (b *Buffer) lineRows(r, contentWidth, tabWidth int) int {
	if lineWidth(b.lines[r], tabWidth) <= contentWidth {
		return 1
	}
	return len(wrapLine(layoutLine(b.lines[r], tabWidth), contentWidth))
}

// cursorInLine returns the row within its (wrapped) line that shows the
// cursor, and the cursor's column on that row.
func (b *Buffer) cursorInLine(contentWidth, tabWidth int) (row, col int) {
	ci := b.cursorVisualCol(tabWidth)
	line := b.lines[b.cursor.Row]
	if lineWidth(line, tabWidth) <= contentWidth {
		return 0, min(ci, contentWidth-1)
	}
	row, col = rowOfCell(wrapLine(layoutLine(line, tabWidth), contentWidth), ci)
	return row, min(col, contentWidth-1)
}

// cursorRowFromTop returns the cursor's screen row counted from the first
// row of topLine. It stops counting once it reaches limit, so its cost
// depends on the screen height, not on the size of the file.
func (b *Buffer) cursorRowFromTop(contentWidth, tabWidth, limit int) int {
	rel := 0
	for r := b.topLine; r < b.cursor.Row && rel < limit; r++ {
		rel += b.lineRows(r, contentWidth, tabWidth)
	}
	row, _ := b.cursorInLine(contentWidth, tabWidth)
	return rel + row
}

// UpdateScroll adjusts topLine so the cursor stays visible, accounting for
// wrapped lines and tab expansion.
func (b *Buffer) UpdateScroll(height, contentWidth, tabWidth int) {
	if contentWidth <= 0 {
		contentWidth = 1
	}
	b.topLine = clamp(b.topLine, 0, len(b.lines)-1)
	if b.cursor.Row < b.topLine {
		b.topLine = b.cursor.Row
		return
	}
	if b.cursorRowFromTop(contentWidth, tabWidth, height) < height {
		return
	}
	// Scroll so the cursor sits on the last row: walk up from its line.
	row, _ := b.cursorInLine(contentWidth, tabWidth)
	used := row + 1
	r := b.cursor.Row
	for r > 0 {
		h := b.lineRows(r-1, contentWidth, tabWidth)
		if used+h > height {
			break
		}
		used += h
		r--
	}
	b.topLine = r
}

// Content returns the full buffer text.
func (b *Buffer) Content() string {
	return strings.Join(b.lines, "\n")
}

// FileContent returns the text as it is written to disk, with Windows line
// endings when the file had them.
func (b *Buffer) FileContent() string {
	if b.crlf {
		return strings.Join(b.lines, "\r\n")
	}
	return b.Content()
}

// fromDisk takes text read from a file. If every line ends with CRLF, it
// returns the text with plain LF and true; otherwise (LF, or a mix) it
// returns the text unchanged, so nothing is converted behind your back.
func fromDisk(s string) (string, bool) {
	n := strings.Count(s, "\n")
	if n == 0 || strings.Count(s, "\r\n") != n {
		return s, false
	}
	return strings.ReplaceAll(s, "\r\n", "\n"), true
}

// LoadText sets the buffer to a file's text, noting its line endings.
func (b *Buffer) LoadText(s string) {
	text, crlf := fromDisk(s)
	b.SetContent(text)
	b.crlf = crlf
}

// SetLineEndings switches between LF and CRLF; the file changes on next save.
func (b *Buffer) SetLineEndings(crlf bool) {
	if b.crlf != crlf {
		b.crlf = crlf
		b.modified = true
		b.savedDepth = -1
	}
}

// SetContent loads s into the buffer, resetting all state.
func (b *Buffer) SetContent(s string) {
	b.lines = strings.Split(s, "\n")
	b.cursor = Pos{}
	b.topLine = 0
	b.goalCol = -1
	b.modified = false
	b.selActive = false
	b.undo = nil
	b.redo = nil
	b.open = nil
	b.savedDepth = 0
}

// ReloadText replaces the whole text with s (the file as it is on disk) as
// one undo step, keeps the cursor where it can, and marks the buffer saved.
func (b *Buffer) ReloadText(s string) {
	s, b.crlf = fromDisk(s)
	if s != b.Content() {
		row, col := b.cursor.Row, b.cursor.Col
		b.selActive = false
		b.begin(kindOther)
		last := len(b.lines) - 1
		b.replace(Pos{0, 0}, Pos{last, len(b.lines[last])}, s)
		b.SetCursor(row, col)
		b.end()
	}
	b.MarkSaved()
}

// MarkSaved records the current state as saved, for clean-undo detection.
func (b *Buffer) MarkSaved() {
	b.savedDepth = len(b.undo)
	b.modified = false
}

// SetCursor moves the cursor, clamping to valid bounds and snapping back to
// the start of a character.
func (b *Buffer) SetCursor(row, col int) {
	b.cursor.Row = clamp(row, 0, len(b.lines)-1)
	b.cursor.Col = snapCol(b.lines[b.cursor.Row], col)
}

// snapCol clamps col to line and moves it back onto a character boundary.
func snapCol(line string, col int) int {
	col = clamp(col, 0, len(line))
	for col > 0 && col < len(line) && !utf8.RuneStart(line[col]) {
		col--
	}
	return col
}

// SelectedText returns the currently selected text (empty if no selection).
func (b *Buffer) SelectedText() string {
	if !b.selActive {
		return ""
	}
	start, end := b.selAnchor, b.cursor
	if posLess(end, start) {
		start, end = end, start
	}
	return b.textRange(start, end)
}

// zeroPassword overwrites the cached password bytes with zeros and clears the slice.
func (b *Buffer) zeroPassword() {
	crypto.Wipe(b.password)
	b.password = nil
}

// ClearSelection deactivates the selection.
func (b *Buffer) ClearSelection() { b.selActive = false }

// StartSelection anchors the selection at the current cursor.
func (b *Buffer) StartSelection() {
	b.selAnchor = b.cursor
	b.selActive = true
}

// SelectRange selects from anchor to cursor (either order).
func (b *Buffer) SelectRange(anchor, cursor Pos) {
	b.selAnchor = anchor
	b.cursor = cursor
	b.selActive = anchor != cursor
}

// WordAt returns the start and end of the word (or run of spaces, or of
// punctuation) at p. At the end of a line it takes the character before.
func (b *Buffer) WordAt(p Pos) (Pos, Pos) {
	line := b.lines[p.Row]
	col := p.Col
	if col >= len(line) && col > 0 {
		_, size := utf8.DecodeLastRuneInString(line)
		col = len(line) - size
	}
	if col >= len(line) {
		return p, p
	}
	r, _ := utf8.DecodeRuneInString(line[col:])
	class := charClass(r)
	start := col
	for start > 0 {
		pr, size := utf8.DecodeLastRuneInString(line[:start])
		if charClass(pr) != class {
			break
		}
		start -= size
	}
	end := col
	for end < len(line) {
		nr, size := utf8.DecodeRuneInString(line[end:])
		if charClass(nr) != class {
			break
		}
		end += size
	}
	return Pos{p.Row, start}, Pos{p.Row, end}
}

// LineRange returns the whole of line row, including its line break when
// another line follows.
func (b *Buffer) LineRange(row int) (Pos, Pos) {
	if row < len(b.lines)-1 {
		return Pos{row, 0}, Pos{row + 1, 0}
	}
	return Pos{row, 0}, Pos{row, len(b.lines[row])}
}

// SelectAll selects the entire buffer contents.
func (b *Buffer) SelectAll() {
	b.selAnchor = Pos{0, 0}
	lastRow := len(b.lines) - 1
	b.cursor = Pos{lastRow, len(b.lines[lastRow])}
	b.selActive = true
}

// FindMatches returns all occurrences of term in the buffer.
func (b *Buffer) FindMatches(term string, caseInsensitive, useRegex bool) ([]Match, error) {
	return FindAll(b.lines, term, caseInsensitive, useRegex)
}

// --- Primitive text changes ---

// textEnd returns the position just after text when it is inserted at start.
func textEnd(start Pos, text string) Pos {
	n := strings.Count(text, "\n")
	if n == 0 {
		return Pos{start.Row, start.Col + len(text)}
	}
	return Pos{start.Row + n, len(text) - strings.LastIndexByte(text, '\n') - 1}
}

// textRange returns the text between a and c (a must not be after c).
func (b *Buffer) textRange(a, c Pos) string {
	if a.Row == c.Row {
		return b.lines[a.Row][a.Col:c.Col]
	}
	var sb strings.Builder
	sb.WriteString(b.lines[a.Row][a.Col:])
	for r := a.Row + 1; r < c.Row; r++ {
		sb.WriteByte('\n')
		sb.WriteString(b.lines[r])
	}
	sb.WriteByte('\n')
	sb.WriteString(b.lines[c.Row][:c.Col])
	return sb.String()
}

// rawReplace replaces the text in [a, c) with text, without recording undo.
// It returns the position just after the inserted text.
func (b *Buffer) rawReplace(a, c Pos, text string) Pos {
	head := b.lines[a.Row][:a.Col]
	tail := b.lines[c.Row][c.Col:]
	if a.Row == c.Row && strings.IndexByte(text, '\n') < 0 {
		b.lines[a.Row] = head + text + tail
	} else {
		parts := strings.Split(text, "\n")
		parts[0] = head + parts[0]
		parts[len(parts)-1] += tail
		b.lines = slices.Replace(b.lines, a.Row, c.Row+1, parts...)
	}
	return textEnd(a, text)
}

// replace changes [a, c) to text and records it in the open undo group.
// It returns the position just after the inserted text.
func (b *Buffer) replace(a, c Pos, text string) Pos {
	old := b.textRange(a, c)
	end := b.rawReplace(a, c, text)
	if old != text {
		if b.open == nil {
			b.begin(kindOther)
			defer b.end()
		}
		b.open.edits = append(b.open.edits, edit{start: a, oldText: old, newText: text})
	}
	return end
}

// begin starts an undoable operation of the given kind. Typing, Backspace and
// Delete join the previous step when they carry straight on from it.
func (b *Buffer) begin(kind editKind) {
	if n := len(b.undo); n > 0 && kind != kindOther && !b.selActive && len(b.redo) == 0 {
		top := b.undo[n-1]
		if top.kind == kind && top.after == b.cursor && n != b.savedDepth {
			b.open = top
			return
		}
	}
	b.open = &undoGroup{before: b.cursor, kind: kind}
}

// end closes the operation started by begin.
func (b *Buffer) end() {
	g := b.open
	b.open = nil
	if g == nil || len(g.edits) == 0 {
		return
	}
	g.after = b.cursor
	if n := len(b.undo); n == 0 || b.undo[n-1] != g {
		if b.savedDepth > len(b.undo) {
			b.savedDepth = -1 // the saved state was in the redo stack
		}
		b.undo = append(b.undo, g)
		if len(b.undo) > maxUndoGroups {
			b.undo = b.undo[1:]
			if b.savedDepth >= 0 {
				b.savedDepth--
			}
		}
	}
	b.redo = nil
	b.modified = len(b.undo) != b.savedDepth
}

// --- Undo / Redo ---

// Undo reverts the last edit. Returns false if nothing to undo.
func (b *Buffer) Undo() bool {
	if len(b.undo) == 0 {
		return false
	}
	g := b.undo[len(b.undo)-1]
	b.undo = b.undo[:len(b.undo)-1]
	for i := len(g.edits) - 1; i >= 0; i-- {
		e := g.edits[i]
		b.rawReplace(e.start, textEnd(e.start, e.newText), e.oldText)
	}
	b.redo = append(b.redo, g)
	b.SetCursor(g.before.Row, g.before.Col)
	b.afterHistoryMove()
	return true
}

// Redo reapplies the last undone edit. Returns false if nothing to redo.
func (b *Buffer) Redo() bool {
	if len(b.redo) == 0 {
		return false
	}
	g := b.redo[len(b.redo)-1]
	b.redo = b.redo[:len(b.redo)-1]
	for _, e := range g.edits {
		b.rawReplace(e.start, textEnd(e.start, e.oldText), e.newText)
	}
	b.undo = append(b.undo, g)
	b.SetCursor(g.after.Row, g.after.Col)
	b.afterHistoryMove()
	return true
}

func (b *Buffer) afterHistoryMove() {
	b.modified = len(b.undo) != b.savedDepth
	b.selActive = false
	b.goalCol = -1
}

// --- Editing operations ---

// InsertChar inserts rune r at the cursor, replacing any selection.
func (b *Buffer) InsertChar(r rune) {
	kind := kindType
	// A space after a word starts a new undo step, so undo goes word by word.
	if unicode.IsSpace(r) && !unicode.IsSpace(b.lastTyped) {
		kind = kindOther
	}
	b.begin(kind)
	if kind == kindOther {
		b.open.kind = kindType // later letters of the next word may join it
	}
	b.deleteSelection()
	b.cursor = b.replace(b.cursor, b.cursor, string(r))
	b.lastTyped = r
	b.end()
}

// InsertNewline splits the current line at the cursor, keeping the
// indentation that comes before the cursor.
func (b *Buffer) InsertNewline() {
	b.begin(kindOther)
	b.deleteSelection()
	line := b.lines[b.cursor.Row]
	before := line[:b.cursor.Col]
	indent := before[:len(before)-len(strings.TrimLeft(before, " \t"))]
	b.cursor = b.replace(b.cursor, b.cursor, "\n"+indent)
	b.lastTyped = '\n'
	b.end()
}

// Backspace deletes the character before the cursor (or the selection).
func (b *Buffer) Backspace() {
	b.begin(kindDelBack)
	defer b.end()
	if b.selActive {
		b.deleteSelection()
		return
	}
	row, col := b.cursor.Row, b.cursor.Col
	if col > 0 {
		_, size := utf8.DecodeLastRuneInString(b.lines[row][:col])
		start := Pos{row, col - size}
		b.replace(start, b.cursor, "")
		b.cursor = start
	} else if row > 0 {
		start := Pos{row - 1, len(b.lines[row-1])}
		b.replace(start, b.cursor, "")
		b.cursor = start
	}
}

// Delete deletes the character at the cursor (or the selection).
func (b *Buffer) Delete() {
	b.begin(kindDelFwd)
	defer b.end()
	if b.selActive {
		b.deleteSelection()
		return
	}
	row, col := b.cursor.Row, b.cursor.Col
	line := b.lines[row]
	if col < len(line) {
		_, size := utf8.DecodeRuneInString(line[col:])
		b.replace(b.cursor, Pos{row, col + size}, "")
	} else if row < len(b.lines)-1 {
		b.replace(b.cursor, Pos{row + 1, 0}, "")
	}
}

// DeleteSelection removes the selected text as one undo step.
func (b *Buffer) DeleteSelection() {
	b.begin(kindOther)
	b.deleteSelection()
	b.end()
}

// deleteSelection removes the selected text inside the open operation.
func (b *Buffer) deleteSelection() {
	if !b.selActive {
		return
	}
	start, end := b.selAnchor, b.cursor
	if posLess(end, start) {
		start, end = end, start
	}
	b.selActive = false
	b.replace(start, end, "")
	b.cursor = start
}

// InsertText inserts text at the cursor as one undo step, exactly as given
// (no auto-indent). Used for paste.
func (b *Buffer) InsertText(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	b.begin(kindOther)
	b.deleteSelection()
	b.cursor = b.replace(b.cursor, b.cursor, s)
	b.lastTyped = 0
	b.end()
}

// ReplaceMatch replaces the text at match m with replacement.
func (b *Buffer) ReplaceMatch(m Match, replacement string) {
	b.begin(kindOther)
	b.cursor = b.replace(m.Start, m.End, replacement)
	b.end()
}

// ReplaceAll replaces every match as one undo step. repl gives the
// replacement text for a match; matches must be in buffer order.
func (b *Buffer) ReplaceAll(matches []Match, repl func(Match) string) {
	b.begin(kindOther)
	for i := len(matches) - 1; i >= 0; i-- {
		b.replace(matches[i].Start, matches[i].End, repl(matches[i]))
	}
	if len(matches) > 0 {
		b.cursor = matches[0].Start
	}
	b.end()
}

// DuplicateLine inserts a copy of the current line below and moves down.
func (b *Buffer) DuplicateLine() {
	b.begin(kindOther)
	row := b.cursor.Row
	line := b.lines[row]
	b.replace(Pos{row, len(line)}, Pos{row, len(line)}, "\n"+line)
	b.cursor.Row++
	b.end()
}

// MoveLineUp swaps the current line with the one above.
func (b *Buffer) MoveLineUp() {
	row := b.cursor.Row
	if row == 0 {
		return
	}
	b.begin(kindOther)
	above, cur := b.lines[row-1], b.lines[row]
	b.replace(Pos{row - 1, 0}, Pos{row, len(cur)}, cur+"\n"+above)
	b.cursor.Row--
	b.end()
}

// MoveLineDown swaps the current line with the one below.
func (b *Buffer) MoveLineDown() {
	row := b.cursor.Row
	if row >= len(b.lines)-1 {
		return
	}
	b.begin(kindOther)
	cur, below := b.lines[row], b.lines[row+1]
	b.replace(Pos{row, 0}, Pos{row + 1, len(below)}, below+"\n"+cur)
	b.cursor.Row++
	b.end()
}

// DeleteToEndOfLine deletes from the cursor to the end of the line.
// If the cursor is already at end of line, it joins with the next line.
func (b *Buffer) DeleteToEndOfLine() {
	b.begin(kindOther)
	defer b.end()
	row, col := b.cursor.Row, b.cursor.Col
	line := b.lines[row]
	if col < len(line) {
		b.replace(b.cursor, Pos{row, len(line)}, "")
	} else if row < len(b.lines)-1 {
		b.replace(b.cursor, Pos{row + 1, 0}, "")
	}
}

// --- Cursor movement ---

func (b *Buffer) MoveLeft() {
	if b.cursor.Col > 0 {
		_, size := utf8.DecodeLastRuneInString(b.lines[b.cursor.Row][:b.cursor.Col])
		b.cursor.Col -= size
	} else if b.cursor.Row > 0 {
		b.cursor.Row--
		b.cursor.Col = len(b.lines[b.cursor.Row])
	}
}

func (b *Buffer) MoveRight() {
	line := b.lines[b.cursor.Row]
	if b.cursor.Col < len(line) {
		_, size := utf8.DecodeRuneInString(line[b.cursor.Col:])
		b.cursor.Col += size
	} else if b.cursor.Row < len(b.lines)-1 {
		b.cursor.Row++
		b.cursor.Col = 0
	}
}

// moveVertical moves the cursor to row, keeping the character column it had
// when the run of vertical moves started.
func (b *Buffer) moveVertical(row int) {
	if b.goalCol < 0 {
		b.goalCol = b.CursorCharCol()
	}
	b.cursor.Row = clamp(row, 0, len(b.lines)-1)
	b.cursor.Col = byteOfCharCol(b.lines[b.cursor.Row], b.goalCol)
}

// byteOfCharCol returns the byte offset of character column n in line,
// or the line's length when it is shorter.
func byteOfCharCol(line string, n int) int {
	for i := range line {
		if n == 0 {
			return i
		}
		n--
	}
	return len(line)
}

// ResetGoalCol forgets the column kept by vertical moves.
func (b *Buffer) ResetGoalCol() { b.goalCol = -1 }

func (b *Buffer) MoveUp() {
	if b.cursor.Row > 0 {
		b.moveVertical(b.cursor.Row - 1)
	}
}

func (b *Buffer) MoveDown() {
	if b.cursor.Row < len(b.lines)-1 {
		b.moveVertical(b.cursor.Row + 1)
	}
}

func (b *Buffer) MoveHome() { b.cursor.Col = 0 }
func (b *Buffer) MoveEnd()  { b.cursor.Col = len(b.lines[b.cursor.Row]) }

// charClass groups characters for word movement: 0 space, 1 word, 2 other.
func charClass(r rune) int {
	switch {
	case r == ' ' || r == '\t':
		return 0
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
		return 1
	default:
		return 2
	}
}

// MoveWordRight jumps to the start of the next word.
func (b *Buffer) MoveWordRight() {
	line := b.lines[b.cursor.Row]
	col := b.cursor.Col
	if col >= len(line) {
		if b.cursor.Row < len(b.lines)-1 {
			b.cursor.Row++
			b.cursor.Col = 0
		}
		return
	}
	skip := func(class int) {
		for col < len(line) {
			r, size := utf8.DecodeRuneInString(line[col:])
			if charClass(r) != class {
				return
			}
			col += size
		}
	}
	r, _ := utf8.DecodeRuneInString(line[col:])
	if c := charClass(r); c != 0 {
		skip(c)
	}
	skip(0)
	b.cursor.Col = col
}

// MoveWordLeft jumps to the start of the previous word.
func (b *Buffer) MoveWordLeft() {
	col := b.cursor.Col
	if col == 0 {
		if b.cursor.Row > 0 {
			b.cursor.Row--
			b.cursor.Col = len(b.lines[b.cursor.Row])
		}
		return
	}
	line := b.lines[b.cursor.Row]
	skip := func(class int) {
		for col > 0 {
			r, size := utf8.DecodeLastRuneInString(line[:col])
			if charClass(r) != class {
				return
			}
			col -= size
		}
	}
	skip(0)
	if col > 0 {
		r, _ := utf8.DecodeLastRuneInString(line[:col])
		skip(charClass(r))
	}
	b.cursor.Col = col
}

func (b *Buffer) PageUp(height int) {
	b.moveVertical(b.cursor.Row - height)
	b.topLine = clamp(b.topLine-height, 0, len(b.lines)-1)
}

func (b *Buffer) PageDown(height int) {
	b.moveVertical(b.cursor.Row + height)
}
