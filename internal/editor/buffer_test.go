package editor

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func newBuf(content string) *Buffer {
	b := NewBuffer()
	b.SetContent(content)
	return b
}

func typeInto(b *Buffer, s string) {
	for _, r := range s {
		if r == '\n' {
			b.InsertNewline()
		} else {
			b.InsertChar(r)
		}
	}
}

func wantContent(t *testing.T, b *Buffer, want string) {
	t.Helper()
	got := b.Content()
	if got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("content is not valid UTF-8: %q", got)
	}
}

func TestTypeAndBackspaceDiacritics(t *testing.T) {
	b := newBuf("")
	typeInto(b, "x // șțăî")
	wantContent(t, b, "x // șțăî")
	b.Backspace()
	b.Backspace()
	wantContent(t, b, "x // șț")
	if got := b.CursorCharCol(); got != 7 {
		t.Fatalf("cursor char col = %d, want 7", got)
	}
}

func TestMoveAndDeleteOverMultibyte(t *testing.T) {
	b := newBuf("aș😀b")
	b.MoveRight() // after a
	b.MoveRight() // after ș
	if b.cursor.Col != 3 {
		t.Fatalf("col = %d, want 3 (after ș)", b.cursor.Col)
	}
	b.Delete() // removes the emoji
	wantContent(t, b, "așb")
	b.MoveLeft()
	b.InsertChar('ț')
	wantContent(t, b, "ațșb")
}

func TestSetCursorSnapsToCharacterStart(t *testing.T) {
	b := newBuf("ăb")
	b.SetCursor(0, 1) // middle of ă
	if b.cursor.Col != 0 {
		t.Fatalf("col = %d, want 0", b.cursor.Col)
	}
}

func TestWordMovementTreatsDiacriticsAsLetters(t *testing.T) {
	b := newBuf("foo ștefan, bar")
	b.MoveWordRight()
	if got := b.CursorCharCol(); got != 4 {
		t.Fatalf("after 1st word right: col %d, want 4", got)
	}
	b.MoveWordRight()
	if got := b.CursorCharCol(); got != 10 {
		t.Fatalf("after 2nd word right: col %d, want 10 (at the comma)", got)
	}
	b.MoveEnd()
	b.MoveWordLeft()
	if got := b.CursorCharCol(); got != 12 {
		t.Fatalf("word left from end: col %d, want 12", got)
	}
	b.MoveWordLeft()
	b.MoveWordLeft()
	if got := b.CursorCharCol(); got != 4 {
		t.Fatalf("word left to ștefan: col %d, want 4", got)
	}
}

func TestVerticalMoveKeepsColumn(t *testing.T) {
	b := newBuf("ăăăă\nab\nșșșș")
	b.SetCursor(0, len("ăăă")) // character column 3
	b.MoveDown()
	if b.cursor != (Pos{1, 2}) {
		t.Fatalf("down onto short line: %v, want {1 2}", b.cursor)
	}
	b.MoveDown()
	if got := b.CursorCharCol(); got != 3 {
		t.Fatalf("down again: char col %d, want 3 (kept)", got)
	}
}

func TestUndoGoesWordByWord(t *testing.T) {
	b := newBuf("")
	typeInto(b, "hello world")
	b.Undo()
	wantContent(t, b, "hello")
	b.Undo()
	wantContent(t, b, "")
	if b.Undo() {
		t.Fatal("undo with nothing left returned true")
	}
	b.Redo()
	b.Redo()
	wantContent(t, b, "hello world")
}

func TestUndoIsNotCappedAtAHundredKeys(t *testing.T) {
	b := newBuf("")
	for i := 0; i < 300; i++ {
		typeInto(b, "ab ")
	}
	for b.Undo() {
	}
	wantContent(t, b, "")
}

func TestModifiedFollowsSavedState(t *testing.T) {
	b := newBuf("a")
	if b.modified {
		t.Fatal("fresh buffer is modified")
	}
	b.MoveEnd()
	b.InsertChar('b')
	if !b.modified {
		t.Fatal("typing did not mark modified")
	}
	b.Undo()
	if b.modified {
		t.Fatal("undo back to the opened text is still modified")
	}
	b.Redo()
	b.MarkSaved()
	b.InsertChar('c') // must not join the saved step
	b.Undo()
	wantContent(t, b, "ab")
	if b.modified {
		t.Fatal("undo back to the saved text is still modified")
	}
	b.Undo()
	if !b.modified {
		t.Fatal("undo past the save is not modified")
	}
}

func TestSavedStateLostAfterBranching(t *testing.T) {
	b := newBuf("")
	typeInto(b, "a")
	b.MarkSaved()
	b.Undo()
	typeInto(b, "x") // the saved "a" can no longer be reached
	b.Undo()
	if !b.modified {
		t.Fatal("empty text reported as saved, but the save was \"a\"")
	}
}

func TestInsertTextIsOneStepWithoutIndent(t *testing.T) {
	b := newBuf("    x")
	b.MoveEnd()
	b.InsertText("\r\nif y {\r\n    z()\r\n}")
	wantContent(t, b, "    x\nif y {\n    z()\n}")
	if b.cursor != (Pos{3, 1}) {
		t.Fatalf("cursor %v, want {3 1}", b.cursor)
	}
	b.Undo()
	wantContent(t, b, "    x")
}

func TestNewlineKeepsIndentBeforeCursorOnly(t *testing.T) {
	b := newBuf("\t\tfoo")
	b.SetCursor(0, 1) // between the two tabs
	b.InsertNewline()
	wantContent(t, b, "\t\n\t\tfoo")
	b.SetContent("  foo")
	b.MoveEnd()
	b.InsertNewline()
	wantContent(t, b, "  foo\n  ")
}

func TestSelectionReplaceAndUndo(t *testing.T) {
	b := newBuf("one\ntwo\nthree")
	b.SetCursor(0, 1)
	b.StartSelection()
	b.SetCursor(2, 2)
	if got := b.SelectedText(); got != "ne\ntwo\nth" {
		t.Fatalf("selected %q", got)
	}
	b.InsertChar('X')
	wantContent(t, b, "oXree")
	b.Undo()
	wantContent(t, b, "one\ntwo\nthree")
}

func TestLineOperationsUndo(t *testing.T) {
	b := newBuf("a\nb\nc")
	b.SetCursor(1, 0)
	b.MoveLineUp()
	wantContent(t, b, "b\na\nc")
	b.MoveLineDown()
	b.MoveLineDown()
	wantContent(t, b, "a\nc\nb")
	b.DuplicateLine()
	wantContent(t, b, "a\nc\nb\nb")
	b.SetCursor(0, 1)
	b.DeleteToEndOfLine() // at end: joins next line
	wantContent(t, b, "ac\nb\nb")
	for b.Undo() {
	}
	wantContent(t, b, "a\nb\nc")
}

func TestBackspaceAndDeleteJoinLines(t *testing.T) {
	b := newBuf("ab\ncd")
	b.SetCursor(1, 0)
	b.Backspace()
	wantContent(t, b, "abcd")
	b.Delete()
	wantContent(t, b, "abd")
	b.Undo()
	b.Undo()
	wantContent(t, b, "ab\ncd")
}

func TestReplaceAllIsOneStep(t *testing.T) {
	b := newBuf("cat ș cat\ncat")
	matches, _ := FindAll(b.lines, "cat", false, false)
	b.ReplaceAll(matches, func(Match) string { return "dog" })
	wantContent(t, b, "dog ș dog\ndog")
	b.Undo()
	wantContent(t, b, "cat ș cat\ncat")
}

func TestCaseInsensitiveSearchOffsets(t *testing.T) {
	// Lower-casing "İ" makes it longer; matches must still point at the text.
	lines := []string{"İstanbul ȘTEFAN ștefan"}
	m, err := FindAll(lines, "ștefan", true, false)
	if err != nil || len(m) != 2 {
		t.Fatalf("matches %v, err %v", m, err)
	}
	for _, x := range m {
		if got := lines[0][x.Start.Col:x.End.Col]; got != "ȘTEFAN" && got != "ștefan" {
			t.Fatalf("match covers %q", got)
		}
	}
}

func TestUpdateScrollKeepsCursorVisible(t *testing.T) {
	var lines []string
	for i := 0; i < 100; i++ {
		lines = append(lines, "short")
	}
	lines[88] = strings.Repeat("w", 25) // wraps to 3 rows at width 10
	b := newBuf(strings.Join(lines, "\n"))

	b.SetCursor(90, 0)
	b.UpdateScroll(10, 10, 4)
	// rows from 83: 83..87 (5) + 88 (3) + 89 (1) + 90 (1) = 10
	if b.topLine != 83 {
		t.Fatalf("scrolling down: topLine %d, want 83", b.topLine)
	}
	if got := b.cursorRowFromTop(10, 4, 10); got != 9 {
		t.Fatalf("cursor on screen row %d, want 9 (last)", got)
	}

	b.SetCursor(88, 22) // third row of the wrapped line
	b.UpdateScroll(10, 10, 4)
	if b.topLine != 83 {
		t.Fatalf("cursor already visible: topLine moved to %d", b.topLine)
	}

	b.SetCursor(10, 0)
	b.UpdateScroll(10, 10, 4)
	if b.topLine != 10 {
		t.Fatalf("scrolling up: topLine %d, want 10", b.topLine)
	}
}
