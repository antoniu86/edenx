package editor

import (
	"crypto/aes"
	"crypto/cipher"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"edenx.dev/eden/internal/config"
	"edenx.dev/eden/internal/crypto"
	"github.com/gdamore/tcell/v2"
	"golang.org/x/crypto/argon2"
)

func newTestEditor(t *testing.T) (*Editor, tcell.SimulationScreen) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // never touch the real config or recent list
	s := tcell.NewSimulationScreen("UTF-8")
	e, err := newWithScreen(config.Default(), s)
	if err != nil {
		t.Fatal(err)
	}
	e.recent = nil
	e.root = t.TempDir()
	s.SetSize(80, 24)
	t.Cleanup(e.Close)
	return e, s
}

func press(e *Editor, k tcell.Key) {
	mod := tcell.ModNone
	if k >= tcell.KeyCtrlA && k <= tcell.KeyCtrlZ {
		mod = tcell.ModCtrl
	}
	e.handleKey(tcell.NewEventKey(k, 0, mod))
	e.draw() // every key is followed by a frame, as in the real loop
}

func pressAlt(e *Editor, r rune) {
	e.handleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModAlt))
	e.draw()
}

func typeKeys(e *Editor, s string) {
	for _, r := range s {
		switch r {
		case '\n':
			e.handleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		case '\t':
			e.handleKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
		default:
			e.handleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
		}
		e.draw()
	}
}

func click(e *Editor, x, y int) {
	e.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	e.draw()
}

// screenRow returns what row y of the screen shows.
func screenRow(s tcell.SimulationScreen, y int) string {
	cells, w, _ := s.GetContents()
	var sb strings.Builder
	for x := 0; x < w; x++ {
		c := cells[y*w+x]
		if len(c.Runes) > 0 {
			sb.WriteString(string(c.Runes))
		}
	}
	return sb.String()
}

// screenText returns the whole screen as lines.
func screenText(s tcell.SimulationScreen) string {
	_, _, h := s.GetContents()
	var rows []string
	for y := 0; y < h; y++ {
		rows = append(rows, strings.TrimRight(screenRow(s, y), " "))
	}
	return strings.Join(rows, "\n")
}

func findOnScreen(t *testing.T, s tcell.SimulationScreen, want string) (int, int) {
	t.Helper()
	_, _, h := s.GetContents()
	for y := 0; y < h; y++ {
		row := screenRow(s, y)
		if i := strings.Index(row, want); i >= 0 {
			return utf8.RuneCountInString(row[:i]), y
		}
	}
	t.Fatalf("%q not on screen:\n%s", want, screenText(s))
	return 0, 0
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func writeEncrypted(t *testing.T, path, content, pw string) {
	t.Helper()
	enc, err := crypto.Encrypt([]byte(content), []byte(pw))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, enc, 0600); err != nil {
		t.Fatal(err)
	}
}

func decryptFile(t *testing.T, path, pw string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := crypto.Decrypt(data, []byte(pw))
	if err != nil {
		t.Fatalf("decrypt %s: %v", path, err)
	}
	return string(plain)
}

// --- Phase 1 behaviour ---

func TestTypingDiacriticsSavesValidUTF8(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "ro.txt")
	if err := e.OpenFile(p); err != nil {
		t.Fatal(err)
	}
	typeKeys(e, "Ștefan // șțăî")
	press(e, tcell.KeyBackspace2)
	press(e, tcell.KeyBackspace2)
	press(e, tcell.KeyLeft)
	typeKeys(e, "x")
	press(e, tcell.KeyCtrlS)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "Ștefan // șxț" || !utf8.Valid(data) {
		t.Fatalf("saved %q", data)
	}
}

func TestOpenMissingFileStartsEmpty(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "new.txt")
	if err := e.OpenFile(p); err != nil {
		t.Fatalf("opening a new file failed: %v", err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("opening created the file before saving")
	}
	buf := e.currentBuffer()
	if buf.filename != p || buf.Content() != "" || buf.modified {
		t.Fatalf("buffer: name %q content %q modified %v", buf.filename, buf.Content(), buf.modified)
	}
	if !strings.Contains(e.statusMsg, "New file") {
		t.Fatalf("status %q", e.statusMsg)
	}
	typeKeys(e, "hi")
	press(e, tcell.KeyCtrlS)
	if data, _ := os.ReadFile(p); string(data) != "hi" {
		t.Fatalf("saved %q", data)
	}
}

func TestNewEncryptedFileAsksForPasswordTwice(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "notes.ednx")
	if err := e.OpenFile(p); err != nil {
		t.Fatal(err)
	}
	typeKeys(e, "secret ș")
	press(e, tcell.KeyCtrlS)
	if e.mode != ModeDialog || e.dlg.title != "Set a password" {
		t.Fatalf("mode %v, want the password dialog", e.mode)
	}
	typeKeys(e, "pässwörd\npässwörd\n")
	if got := decryptFile(t, p, "pässwörd"); got != "secret ș" {
		t.Fatalf("decrypted %q", got)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0600 {
		t.Fatalf("encrypted file mode %v, want 0600", info.Mode().Perm())
	}
	if e.mode != ModeEdit {
		t.Fatalf("dialog still open after saving")
	}
}

func TestPasswordFieldBackspaceIsPerCharacter(t *testing.T) {
	e, _ := newTestEditor(t)
	e.OpenFile(filepath.Join(t.TempDir(), "n.ednx"))
	typeKeys(e, "x")
	press(e, tcell.KeyCtrlS)
	typeKeys(e, "pwș")
	press(e, tcell.KeyBackspace2)
	if string(e.dlg.pw) != "pw" || e.dlg.value != "" {
		t.Fatalf("field %q (value %q), want %q", e.dlg.pw, e.dlg.value, "pw")
	}
}

func TestBracketedPasteKeepsIndentation(t *testing.T) {
	e, _ := newTestEditor(t)
	typeKeys(e, "    start\n")
	e.handlePaste(tcell.NewEventPaste(true))
	typeKeys(e, "if x {\n    a()\n\tb()\n}")
	e.handlePaste(tcell.NewEventPaste(false))
	buf := e.currentBuffer()
	want := "    start\n    if x {\n    a()\n\tb()\n}"
	if got := buf.Content(); got != want {
		t.Fatalf("content %q, want %q", got, want)
	}
	buf.Undo()
	if got := buf.Content(); got != "    start\n    " {
		t.Fatalf("one undo should remove the whole paste, got %q", got)
	}
}

func TestPasteIntoFindBox(t *testing.T) {
	e, _ := newTestEditor(t)
	e.currentBuffer().SetContent("alpha beta\nbeta")
	press(e, tcell.KeyCtrlF)
	e.handlePaste(tcell.NewEventPaste(true))
	typeKeys(e, "beta")
	e.handlePaste(tcell.NewEventPaste(false))
	if e.mode != ModeFind || e.searchTerm != "beta" || len(e.matches) != 2 {
		t.Fatalf("mode %v search %q, %d matches", e.mode, e.searchTerm, len(e.matches))
	}
}

func TestDrawWideCharactersAndCursor(t *testing.T) {
	e, s := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("世界ab\tc")
	buf.MoveEnd()
	e.draw()
	if got := screenRow(s, 1); !strings.HasPrefix(got, "   1 世界ab  c") {
		t.Fatalf("row 1 = %q", got)
	}
	x, y, visible := s.GetCursor()
	// 5 gutter + 世界 (4) + ab (2) + tab to column 8 (2) + c (1) = 14
	if !visible || x != 14 || y != 1 {
		t.Fatalf("cursor at %d,%d visible=%v, want 14,1", x, y, visible)
	}
	if !strings.Contains(screenRow(s, 23), "1:7") {
		t.Fatalf("status bar %q should show column 7", screenRow(s, 23))
	}
}

func TestReplaceAllIsOneUndo(t *testing.T) {
	e, _ := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("a a a yes no")
	press(e, tcell.KeyCtrlR)
	typeKeys(e, "a")
	press(e, tcell.KeyTab)
	typeKeys(e, "ș y n a") // y/n/a are plain letters in the With field now
	pressAlt(e, 'c')       // match case, so "yes" etc. keep their letters
	press(e, tcell.KeyCtrlA)
	if got := buf.Content(); got != "ș y n a ș y n a ș y n a yes no" {
		t.Fatalf("content %q", got)
	}
	if e.mode != ModeEdit || !strings.Contains(e.statusMsg, "Replaced 3") {
		t.Fatalf("mode %v status %q", e.mode, e.statusMsg)
	}
	buf.Undo()
	if got := buf.Content(); got != "a a a yes no" {
		t.Fatalf("after one undo %q", got)
	}
}

func TestGutterGrowsForLongFiles(t *testing.T) {
	e, s := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent(strings.Repeat("x\n", 123455) + "last")
	buf.SetCursor(123455, 0)
	e.draw()
	if got := screenRow(s, 22); !strings.HasPrefix(got, "123456 last") {
		t.Fatalf("last row = %q", got)
	}
	if x, _, _ := s.GetCursor(); x != 7 {
		t.Fatalf("cursor x = %d, want 7", x)
	}
}

// --- Look C ---

func TestStatusBarModeLabelAndHints(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "server.go")
	writeFile(t, p, "package main\n")
	e.OpenFile(p)
	typeKeys(e, "x")
	row := screenRow(s, 23)
	for _, want := range []string{" EDIT ", "server.go ●", "Go", "1:2", "^P open", "^B files", "F1 keys"} {
		if !strings.Contains(row, want) {
			t.Fatalf("status bar %q lacks %q", row, want)
		}
	}
	press(e, tcell.KeyCtrlF)
	if row := screenRow(s, 23); !strings.HasPrefix(row, " FIND ") {
		t.Fatalf("status bar %q", row)
	}
}

func TestLongLinesWrapAtSpacesWithIndent(t *testing.T) {
	e, s := newTestEditor(t)
	s.SetSize(40, 10)
	buf := e.currentBuffer()
	buf.SetContent("    alpha beta gamma delta epsilon zeta eta theta")
	buf.MoveEnd()
	e.draw()
	// 35 columns of text: the first row ends after a space, the rest is indented.
	if got := strings.TrimRight(screenRow(s, 1), " "); got != "   1     alpha beta gamma delta epsilon" {
		t.Fatalf("row 1 = %q", got)
	}
	if got := strings.TrimRight(screenRow(s, 2), " "); got != "         zeta eta theta" {
		t.Fatalf("row 2 = %q", got)
	}
	x, y, _ := s.GetCursor()
	if x != 23 || y != 2 {
		t.Fatalf("cursor %d,%d, want 23,2", x, y)
	}
}

func TestEncryptFlowCanDeleteOriginal(t *testing.T) {
	e, s := newTestEditor(t)
	dir := t.TempDir()
	orig := filepath.Join(dir, "notes.md")
	writeFile(t, orig, "db password: river")
	e.OpenFile(orig)
	press(e, tcell.KeyCtrlE)
	d := e.dlg
	if d == nil || d.step != 1 || d.value != filepath.Join(dir, "notes.ednx") {
		t.Fatalf("step 1 dialog: %+v", d)
	}
	findOnScreen(t, s, "Save encrypted · step 1 of 3")
	findOnScreen(t, s, "Delete notes.md after saving")
	if row := screenRow(s, 23); !strings.Contains(row, "ENCRYPT") || !strings.Contains(row, "notes.md → notes.ednx") {
		t.Fatalf("status bar %q", row)
	}
	press(e, tcell.KeyTab) // to the checkbox
	typeKeys(e, " ")
	if !d.check.on {
		t.Fatal("space did not tick the checkbox")
	}
	press(e, tcell.KeyEnter)
	if e.dlg.step != 2 || !e.dlg.secret {
		t.Fatalf("step 2: %+v", e.dlg)
	}
	typeKeys(e, "river-copper-falcon-82")
	findOnScreen(t, s, "strong")
	press(e, tcell.KeyEnter)
	typeKeys(e, "river-copper-falcon")
	press(e, tcell.KeyEnter)
	if e.dlg == nil || e.dlg.note != "The passwords don't match." {
		t.Fatalf("mismatch not reported: %+v", e.dlg)
	}
	typeKeys(e, "-82")
	findOnScreen(t, s, "✓ Passwords match")
	press(e, tcell.KeyEnter)

	enc := filepath.Join(dir, "notes.ednx")
	if got := decryptFile(t, enc, "river-copper-falcon-82"); got != "db password: river" {
		t.Fatalf("decrypted %q", got)
	}
	if _, err := os.Stat(orig); err == nil {
		t.Fatal("notes.md was not deleted")
	}
	buf := e.currentBuffer()
	if buf.filename != enc || !buf.encrypted || e.mode != ModeEdit {
		t.Fatalf("buffer now %q encrypted=%v mode %v", buf.filename, buf.encrypted, e.mode)
	}
	if !strings.Contains(e.statusMsg, "deleted notes.md") {
		t.Fatalf("status %q", e.statusMsg)
	}
	// Ctrl+S now saves with the same password, without asking.
	typeKeys(e, "!")
	press(e, tcell.KeyCtrlS)
	if e.mode != ModeEdit {
		t.Fatal("Ctrl+S on an unlocked encrypted file asked something")
	}
	if got := decryptFile(t, enc, "river-copper-falcon-82"); got != "!db password: river" {
		t.Fatalf("after Ctrl+S: %q", got)
	}
}

func TestEncryptKeepsOriginalByDefault(t *testing.T) {
	e, _ := newTestEditor(t)
	dir := t.TempDir()
	orig := filepath.Join(dir, "a.txt")
	writeFile(t, orig, "x")
	e.OpenFile(orig)
	press(e, tcell.KeyCtrlE)
	press(e, tcell.KeyEnter)
	typeKeys(e, "pw\npw\n")
	if _, err := os.Stat(orig); err != nil {
		t.Fatal("a.txt was deleted without the box ticked")
	}
	decryptFile(t, filepath.Join(dir, "a.ednx"), "pw")
}

func TestChangePassword(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "s.ednx")
	writeEncrypted(t, p, "secret", "old")
	e.OpenFile(p)
	typeKeys(e, "old\n")
	press(e, tcell.KeyCtrlE)
	if e.dlg == nil || e.dlg.title != "Change password" {
		t.Fatalf("dialog %+v", e.dlg)
	}
	typeKeys(e, "new\nnew\n")
	if got := decryptFile(t, p, "new"); got != "secret" {
		t.Fatalf("decrypted %q", got)
	}
}

func TestUnlockWrongPasswordStaysOpen(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "s.ednx")
	writeEncrypted(t, p, "the secret", "right")
	e.OpenFile(p)
	e.draw()
	findOnScreen(t, s, "Unlock s.ednx")
	typeKeys(e, "wrong\n")
	if e.mode != ModeDialog || !strings.Contains(e.dlg.note, "Wrong password") || len(e.dlg.pw) != 0 {
		t.Fatalf("after a wrong password: mode %v dialog %+v", e.mode, e.dlg)
	}
	typeKeys(e, "right\n")
	if got := e.currentBuffer().Content(); got != "the secret" || e.mode != ModeEdit {
		t.Fatalf("content %q mode %v", got, e.mode)
	}
}

func TestUnlockSeveralFilesInTurn(t *testing.T) {
	e, _ := newTestEditor(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.ednx"), filepath.Join(dir, "b.ednx")
	writeEncrypted(t, a, "A", "pa")
	writeEncrypted(t, b, "B", "pb")
	e.OpenFile(a)
	e.OpenFile(b)
	if e.dlg.title != "Unlock a.ednx" {
		t.Fatalf("first dialog %q", e.dlg.title)
	}
	typeKeys(e, "pa\n")
	if e.dlg == nil || e.dlg.title != "Unlock b.ednx" {
		t.Fatalf("second dialog %+v", e.dlg)
	}
	press(e, tcell.KeyEscape) // close b without unlocking
	if len(e.buffers) != 1 || e.currentBuffer().Content() != "A" {
		t.Fatalf("%d buffers, current %q", len(e.buffers), e.currentBuffer().Content())
	}
}

func TestQuitDialog(t *testing.T) {
	e, s := newTestEditor(t)
	typeKeys(e, "x")
	press(e, tcell.KeyCtrlQ)
	if e.mode != ModeDialog || e.quit {
		t.Fatal("quit with unsaved changes did not ask")
	}
	findOnScreen(t, s, "Unsaved changes")
	findOnScreen(t, s, "Don't save  D")
	press(e, tcell.KeyEscape)
	if e.mode != ModeEdit || e.quit {
		t.Fatal("Esc did not cancel")
	}
	press(e, tcell.KeyCtrlQ)
	typeKeys(e, "d")
	if !e.quit {
		t.Fatal("D did not quit")
	}
}

func TestSaveAllAsksForUntitledName(t *testing.T) {
	e, _ := newTestEditor(t)
	dir := t.TempDir()
	named := filepath.Join(dir, "named.txt")
	e.OpenFile(named)
	typeKeys(e, "one")
	press(e, tcell.KeyCtrlT)
	typeKeys(e, "two")
	press(e, tcell.KeyCtrlQ)
	press(e, tcell.KeyEnter) // Save all
	if e.dlg == nil || e.dlg.title != "Save as" {
		t.Fatalf("expected Save as for the untitled tab, got %+v", e.dlg)
	}
	untitled := filepath.Join(dir, "two.txt")
	typeKeys(e, untitled+"\n")
	if !e.quit {
		t.Fatal("did not quit after saving everything")
	}
	for p, want := range map[string]string{named: "one", untitled: "two"} {
		if data, _ := os.ReadFile(p); string(data) != want {
			t.Fatalf("%s holds %q", p, data)
		}
	}
}

func TestCloseTabAsksAndSaves(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "a.txt")
	e.OpenFile(p)
	typeKeys(e, "hello")
	press(e, tcell.KeyCtrlT)
	e.activeIdx = 0
	press(e, tcell.KeyCtrlW)
	if e.dlg == nil || e.dlg.title != "Close a.txt?" {
		t.Fatalf("dialog %+v", e.dlg)
	}
	press(e, tcell.KeyEnter)
	if len(e.buffers) != 1 {
		t.Fatalf("%d tabs left", len(e.buffers))
	}
	if data, _ := os.ReadFile(p); string(data) != "hello" {
		t.Fatalf("saved %q", data)
	}
}

func TestSaveAsAsksBeforeReplacing(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "taken.txt")
	writeFile(t, p, "old")
	typeKeys(e, "new")
	press(e, tcell.KeyCtrlS)
	typeKeys(e, p+"\n")
	findOnScreen(t, s, "Replace taken.txt?")
	press(e, tcell.KeyEscape) // back to the name
	if e.dlg == nil || e.dlg.title != "Save as" {
		t.Fatalf("Back did not return to Save as: %+v", e.dlg)
	}
	press(e, tcell.KeyEnter)
	press(e, tcell.KeyEnter) // Replace
	if data, _ := os.ReadFile(p); string(data) != "new" {
		t.Fatalf("file holds %q", data)
	}
}

func TestGoToLine(t *testing.T) {
	e, _ := newTestEditor(t)
	e.currentBuffer().SetContent("a\nb\nc\nd")
	press(e, tcell.KeyCtrlJ)
	typeKeys(e, "3x\n") // letters are ignored
	if got := e.currentBuffer().cursor; got != (Pos{2, 0}) || e.mode != ModeEdit {
		t.Fatalf("cursor %v mode %v", got, e.mode)
	}
}

func TestFindBoxNextPreviousAndCase(t *testing.T) {
	e, s := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("Foo foo FOO")
	press(e, tcell.KeyCtrlF)
	typeKeys(e, "foo")
	findOnScreen(t, s, "1/3")
	press(e, tcell.KeyEnter)
	if buf.cursor.Col != 4 {
		t.Fatalf("Enter: cursor %v", buf.cursor)
	}
	press(e, tcell.KeyUp)
	if buf.cursor.Col != 0 {
		t.Fatalf("Up: cursor %v", buf.cursor)
	}
	pressAlt(e, 'c') // match case
	if len(e.matches) != 1 {
		t.Fatalf("match case: %d matches", len(e.matches))
	}
	press(e, tcell.KeyEscape)
	// Ctrl+F again shows the old term selected: typing replaces it.
	press(e, tcell.KeyCtrlF)
	typeKeys(e, "FOO")
	if e.searchTerm != "FOO" {
		t.Fatalf("term %q", e.searchTerm)
	}
}

func TestFinderOpensByFuzzyName(t *testing.T) {
	e, s := newTestEditor(t)
	writeFile(t, filepath.Join(e.root, "cmd", "serve.go"), "")
	writeFile(t, filepath.Join(e.root, "server.go"), "package main")
	writeFile(t, filepath.Join(e.root, "resolver.go"), "")
	writeFile(t, filepath.Join(e.root, ".git", "config"), "")
	press(e, tcell.KeyCtrlP)
	if e.mode != ModeFinder || len(e.finder.files) != 3 {
		t.Fatalf("mode %v files %v", e.mode, e.finder.files)
	}
	typeKeys(e, "srv")
	findOnScreen(t, s, "Open a file or tab")
	if got := e.finder.results[0].path; got != "server.go" {
		t.Fatalf("best match %q", got)
	}
	press(e, tcell.KeyEnter)
	if got := e.currentBuffer().Content(); got != "package main" || e.mode != ModeEdit {
		t.Fatalf("opened %q mode %v", got, e.mode)
	}
}

func TestRecentListSkipsEncryptedFiles(t *testing.T) {
	e, s := newTestEditor(t)
	plain := filepath.Join(e.root, "plain.txt")
	secret := filepath.Join(e.root, "secret.ednx")
	writeFile(t, plain, "p")
	writeEncrypted(t, secret, "s", "pw")
	e.OpenFile(plain)
	e.OpenFile(secret)
	typeKeys(e, "pw\n")
	if len(e.recent) != 1 || !strings.HasSuffix(e.recent[0], "plain.txt") {
		t.Fatalf("recent = %v", e.recent)
	}
	data, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".config", "eden", "recent.json"))
	if strings.Contains(string(data), "secret") || !strings.Contains(string(data), "plain.txt") {
		t.Fatalf("recent.json = %s", data)
	}
	// Close plain.txt: it is then listed under RECENT (open files show as tabs).
	e.activeIdx = 0
	press(e, tcell.KeyCtrlW)
	press(e, tcell.KeyCtrlP)
	findOnScreen(t, s, "RECENT")
	findOnScreen(t, s, "plain.txt")
	findOnScreen(t, s, "Encrypted files are never kept in the recent list.")
}

func TestSidebarOpensFiles(t *testing.T) {
	e, s := newTestEditor(t)
	writeFile(t, filepath.Join(e.root, "docs", "guide.md"), "# Guide")
	writeFile(t, filepath.Join(e.root, "main.go"), "package main")
	press(e, tcell.KeyCtrlB)
	if e.mode != ModeSidebar {
		t.Fatalf("mode %v", e.mode)
	}
	findOnScreen(t, s, "FILES")
	findOnScreen(t, s, "▸ docs")
	// Rows: root, docs/, main.go. Open docs, then pick guide.md.
	press(e, tcell.KeyDown)
	press(e, tcell.KeyRight)
	findOnScreen(t, s, "▾ docs")
	press(e, tcell.KeyDown)
	press(e, tcell.KeyEnter)
	if got := e.currentBuffer().Content(); got != "# Guide" || e.mode != ModeEdit {
		t.Fatalf("opened %q mode %v", got, e.mode)
	}
	// The text moved right to make room.
	if got := screenRow(s, 1); !strings.Contains(got, "│   1 # Guide") {
		t.Fatalf("row 1 = %q", got)
	}
	// Ctrl+B gives the list the keyboard, a second Ctrl+B hides it.
	press(e, tcell.KeyCtrlB)
	press(e, tcell.KeyCtrlB)
	if e.side.open || e.mode != ModeEdit {
		t.Fatalf("sidebar open=%v mode %v", e.side.open, e.mode)
	}
}

func TestSidebarNeedsRoom(t *testing.T) {
	e, s := newTestEditor(t)
	s.SetSize(60, 20)
	press(e, tcell.KeyCtrlB)
	if e.side.open || !strings.Contains(e.statusMsg, "70 columns") {
		t.Fatalf("open=%v status %q", e.side.open, e.statusMsg)
	}
}

func TestMouseTabsAndDragSelect(t *testing.T) {
	e, s := newTestEditor(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	writeFile(t, a, "hello world")
	writeFile(t, b, "bee")
	e.OpenFile(a)
	e.OpenFile(b)
	e.draw()
	x, y := findOnScreen(t, s, "a.txt")
	click(e, x, y)
	if e.activeIdx != 0 {
		t.Fatalf("clicking a.txt left tab %d active", e.activeIdx)
	}
	// Drag over "world" (columns 11..16 after the 5-column gutter).
	e.handleMouse(tcell.NewEventMouse(11, 1, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(16, 1, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(16, 1, tcell.ButtonNone, 0))
	if got := e.currentBuffer().SelectedText(); got != "world" {
		t.Fatalf("selected %q", got)
	}
	// The × of b.txt closes it.
	e.draw()
	x, y = findOnScreen(t, s, "b.txt × ")
	click(e, x+len("b.txt "), y)
	if len(e.buffers) != 1 {
		t.Fatalf("%d tabs after clicking ×", len(e.buffers))
	}
}

func TestEveryScreenDrawsInEveryTheme(t *testing.T) {
	for _, name := range ThemeOrder {
		for _, size := range [][2]int{{80, 24}, {40, 12}, {120, 40}} {
			e, s := newTestEditor(t)
			s.SetSize(size[0], size[1])
			e.cfg.Theme = name
			e.theme = GetTheme(name)
			p := filepath.Join(e.root, "x.go")
			writeFile(t, p, "package main\n\nfunc main() {}\n")
			e.OpenFile(p)
			steps := []func(){
				func() { press(e, tcell.KeyCtrlF); press(e, tcell.KeyEscape) },
				func() { press(e, tcell.KeyCtrlR); press(e, tcell.KeyEscape) },
				func() {
					press(e, tcell.KeyCtrlE)
					press(e, tcell.KeyEnter)
					typeKeys(e, "pw")
					press(e, tcell.KeyEnter)
					press(e, tcell.KeyEscape) // back to the password
					press(e, tcell.KeyEscape) // back to the name
					press(e, tcell.KeyEscape) // cancel
				},
				func() { press(e, tcell.KeyCtrlP); press(e, tcell.KeyEscape) },
				func() { press(e, tcell.KeyCtrlB); press(e, tcell.KeyCtrlB) },
				func() { press(e, tcell.KeyF1); press(e, tcell.KeyEscape) },
				func() { press(e, tcell.KeyCtrlJ); press(e, tcell.KeyEscape) },
				func() { typeKeys(e, "x"); press(e, tcell.KeyCtrlQ); press(e, tcell.KeyEscape) },
			}
			for i, step := range steps {
				step()
				if e.mode != ModeEdit {
					t.Fatalf("%s %v step %d: left in mode %v\n%s", name, size, i, e.mode, screenText(s))
				}
			}
		}
	}
}

func TestHelpShowsEveryKey(t *testing.T) {
	e, s := newTestEditor(t)
	s.SetSize(100, 60)
	press(e, tcell.KeyF1)
	for _, line := range helpLines {
		key, what, ok := strings.Cut(line, "|")
		if !ok {
			continue
		}
		if textWidth(key) >= helpKeyW {
			t.Errorf("key %q is wider than the keys column", key)
		}
		if !strings.Contains(screenText(s), key+strings.Repeat(" ", helpKeyW-textWidth(key))+what) {
			t.Errorf("no row shows %q then %q:\n%s", key, what, screenText(s))
		}
	}
}

func TestCtrlPListsOpenTabsAndFlipsBetweenTwo(t *testing.T) {
	e, s := newTestEditor(t)
	a, b := filepath.Join(e.root, "a.txt"), filepath.Join(e.root, "b.txt")
	writeFile(t, a, "A")
	writeFile(t, b, "B")
	e.OpenFile(a)
	e.draw()
	e.OpenFile(b)
	e.draw()
	press(e, tcell.KeyCtrlT) // a third, untitled tab
	typeKeys(e, "new")

	press(e, tcell.KeyCtrlP)
	findOnScreen(t, s, "OPEN TABS")
	findOnScreen(t, s, "current")
	f := e.finder
	if len(f.results) < 3 || f.results[0].tab == nil || f.results[2].path != "[untitled]" {
		t.Fatalf("results %+v", f.results)
	}
	if got := f.results[f.idx].path; got != "b.txt" {
		t.Fatalf("starts on %q, want the previous tab b.txt", got)
	}
	press(e, tcell.KeyEnter)
	if e.currentBuffer().Content() != "B" {
		t.Fatalf("Enter did not switch to b.txt")
	}
	// Ctrl+P, Enter again goes back to the untitled tab.
	press(e, tcell.KeyCtrlP)
	press(e, tcell.KeyEnter)
	if e.currentBuffer().Content() != "new" {
		t.Fatalf("second Ctrl+P, Enter landed on %q", e.currentBuffer().Content())
	}
	// The open files are not listed again under RECENT.
	press(e, tcell.KeyCtrlP)
	n := 0
	for _, it := range e.finder.results {
		if it.abs == a {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("a.txt listed %d times", n)
	}
}

func TestCtrlPWithOneTabShowsNoTabSection(t *testing.T) {
	e, s := newTestEditor(t)
	writeFile(t, filepath.Join(e.root, "x.go"), "")
	press(e, tcell.KeyCtrlP)
	if strings.Contains(screenText(s), "OPEN TABS") {
		t.Fatal("OPEN TABS shown with a single tab")
	}
}

func TestSidebarWidthFollowsWindowAndCanBeSet(t *testing.T) {
	e, s := newTestEditor(t)
	for _, c := range [][2]int{{80, 24}, {157, 39}, {220, 40}} {
		if got := e.sideWidth(c[0]); got != c[1] {
			t.Errorf("auto width at %d columns = %d, want %d", c[0], got, c[1])
		}
	}
	s.SetSize(157, 30)
	writeFile(t, filepath.Join(e.root, "a.txt"), "")
	press(e, tcell.KeyCtrlB)
	typeKeys(e, ">>")
	if e.cfg.SidebarWidth != 43 {
		t.Fatalf("after >> width = %d, want 43", e.cfg.SidebarWidth)
	}
	typeKeys(e, "<")
	data, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".config", "eden", "config.json"))
	if !strings.Contains(string(data), `"sidebar_width": 41`) {
		t.Fatalf("width not saved: %s", data)
	}
	// The text moves with the border.
	if got := screenRow(s, 1); !strings.Contains(got, "│   1") || utf8.RuneCountInString(got[:strings.Index(got, "│")]) != 40 {
		t.Fatalf("row 1 = %q", got)
	}
}

func TestDragSidebarBorder(t *testing.T) {
	e, s := newTestEditor(t)
	s.SetSize(120, 30)
	writeFile(t, filepath.Join(e.root, "a.txt"), "")
	press(e, tcell.KeyCtrlB)
	border := e.sideWidth(120) - 1 // 29
	e.handleMouse(tcell.NewEventMouse(border, 5, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(border+20, 5, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(border+20, 5, tcell.ButtonNone, 0))
	if e.cfg.SidebarWidth != border+21 || e.dragSide {
		t.Fatalf("width %d dragging=%v, want %d", e.cfg.SidebarWidth, e.dragSide, border+21)
	}
	// It can't squeeze the text below 40 columns.
	e.handleMouse(tcell.NewEventMouse(border+20, 5, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(110, 5, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(110, 5, tcell.ButtonNone, 0))
	if e.cfg.SidebarWidth != 80 {
		t.Fatalf("width %d, want 80 (120 - 40)", e.cfg.SidebarWidth)
	}
}

func TestSidebarStatusShowsFullPath(t *testing.T) {
	e, s := newTestEditor(t)
	writeFile(t, filepath.Join(e.root, "curs_python", "tema_13", "antoniu_tema_13_varianta_finala.py"), "")
	press(e, tcell.KeyCtrlB)
	press(e, tcell.KeyDown)
	press(e, tcell.KeyRight) // open curs_python
	press(e, tcell.KeyDown)
	press(e, tcell.KeyRight) // open tema_13
	press(e, tcell.KeyDown)
	if row := screenRow(s, 23); !strings.Contains(row, "curs_python/tema_13/antoniu_tema_13_varianta_finala.py") {
		t.Fatalf("status bar %q", row)
	}
	// The row itself keeps the end of the name.
	findOnScreen(t, s, "…")
	findOnScreen(t, s, "finala.py")
}

// changeOnDisk rewrites a file as another program would, with a later time.
func changeOnDisk(t *testing.T, path, content string) {
	t.Helper()
	writeFile(t, path, content)
	later := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func TestUneditedFileReloadsQuietly(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "log.txt")
	writeFile(t, p, "one\ntwo")
	e.OpenFile(p)
	buf := e.currentBuffer()
	buf.SetCursor(1, 2)
	e.checkDisk()
	if buf.Content() != "one\ntwo" || buf.diskChanged {
		t.Fatal("nothing changed, but eden reacted")
	}
	changeOnDisk(t, p, "one\ntwo\nthree")
	e.checkDisk()
	if buf.Content() != "one\ntwo\nthree" || buf.modified || buf.diskChanged {
		t.Fatalf("content %q modified=%v warned=%v", buf.Content(), buf.modified, buf.diskChanged)
	}
	if buf.cursor != (Pos{1, 2}) || !strings.Contains(e.statusMsg, "reloaded") {
		t.Fatalf("cursor %v status %q", buf.cursor, e.statusMsg)
	}
	buf.Undo()
	if buf.Content() != "one\ntwo" {
		t.Fatalf("Ctrl+Z after a reload gives %q", buf.Content())
	}
}

func TestEditedFileGetsWarningBar(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(e.root, "server.go")
	writeFile(t, p, "package main")
	e.OpenFile(p)
	typeKeys(e, "// mine\n")
	changeOnDisk(t, p, "package theirs")
	e.checkDisk()
	e.draw()
	buf := e.currentBuffer()
	if !buf.diskChanged || buf.Content() != "// mine\npackage main" {
		t.Fatalf("warned=%v content %q", buf.diskChanged, buf.Content())
	}
	findOnScreen(t, s, "⚠ server.go changed on disk.")
	findOnScreen(t, s, "Reload  ^L")
	findOnScreen(t, s, "Keep mine")
	if row := screenRow(s, 0); !strings.Contains(row, "server.go ⚠") {
		t.Fatalf("tab bar %q", row)
	}
	if row := screenRow(s, 2); !strings.HasPrefix(row, "   1 // mine") {
		t.Fatalf("text should start under the bar, row 2 = %q", row)
	}
	// Typing still goes to the text.
	typeKeys(e, "x")
	if !strings.HasPrefix(buf.Content(), "// mine\nx") {
		t.Fatalf("typing blocked: %q", buf.Content())
	}
	press(e, tcell.KeyCtrlL)
	if buf.Content() != "package theirs" || buf.diskChanged || buf.modified {
		t.Fatalf("after Ctrl+L: %q warned=%v modified=%v", buf.Content(), buf.diskChanged, buf.modified)
	}
	buf.Undo()
	if buf.Content() != "// mine\nxpackage main" {
		t.Fatalf("Ctrl+Z did not bring the edits back: %q", buf.Content())
	}
}

func TestKeepMineThenSaveOverwrites(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(e.root, "a.txt")
	writeFile(t, p, "old")
	e.OpenFile(p)
	typeKeys(e, "mine ")
	changeOnDisk(t, p, "theirs")
	e.checkDisk()
	e.draw()
	x, y := findOnScreen(t, s, "Keep mine")
	click(e, x+1, y)
	if e.currentBuffer().diskChanged {
		t.Fatal("Keep mine did not dismiss the bar")
	}
	press(e, tcell.KeyCtrlS)
	if e.mode != ModeEdit {
		t.Fatal("save asked again after Keep mine")
	}
	if data, _ := os.ReadFile(p); string(data) != "mine old" {
		t.Fatalf("file holds %q", data)
	}
	// Our own save is not mistaken for another program's change.
	e.checkDisk()
	if e.currentBuffer().diskChanged {
		t.Fatal("own save flagged as a change on disk")
	}
}

func TestSaveAsksWhenFileChangedSinceOpening(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(e.root, "a.txt")
	writeFile(t, p, "old")
	e.OpenFile(p)
	typeKeys(e, "mine ")
	changeOnDisk(t, p, "theirs") // before eden's next check
	press(e, tcell.KeyCtrlS)
	findOnScreen(t, s, "a.txt changed on disk")
	typeKeys(e, "r") // Reload theirs
	if got := e.currentBuffer().Content(); got != "theirs" || e.mode != ModeEdit {
		t.Fatalf("content %q mode %v", got, e.mode)
	}
	press(e, tcell.KeyHome) // the reload kept the cursor at column 5
	typeKeys(e, "again ")
	changeOnDisk(t, p, "theirs 2")
	press(e, tcell.KeyCtrlS)
	press(e, tcell.KeyEnter) // Save mine
	if data, _ := os.ReadFile(p); string(data) != "again theirs" {
		t.Fatalf("file holds %q", data)
	}
}

func TestDeletedOnDisk(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(e.root, "gone.txt")
	writeFile(t, p, "keep me")
	e.OpenFile(p)
	os.Remove(p)
	e.checkDisk()
	e.draw()
	buf := e.currentBuffer()
	if !buf.diskGone || !buf.modified {
		t.Fatalf("gone=%v modified=%v", buf.diskGone, buf.modified)
	}
	findOnScreen(t, s, "⚠ gone.txt was deleted on disk.")
	press(e, tcell.KeyCtrlS)
	if data, _ := os.ReadFile(p); string(data) != "keep me" || buf.diskGone {
		t.Fatalf("Ctrl+S did not save it again: %q gone=%v", data, buf.diskGone)
	}
}

func TestEncryptedFileReloadsWithItsPassword(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "s.ednx")
	writeEncrypted(t, p, "v1", "pw")
	e.OpenFile(p)
	typeKeys(e, "pw\n")
	writeEncrypted(t, p, "v2", "pw")
	later := time.Now().Add(5 * time.Second)
	os.Chtimes(p, later, later)
	e.checkDisk()
	if got := e.currentBuffer().Content(); got != "v2" {
		t.Fatalf("content %q", got)
	}
}

func TestReadOnlyFileCanReload(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "app.log")
	writeFile(t, p, "a")
	e.OpenFile(p)
	e.MarkAllReadOnly()
	writeFile(t, p, "a\nb")
	press(e, tcell.KeyCtrlL)
	if got := e.currentBuffer().Content(); got != "a\nb" {
		t.Fatalf("Ctrl+L on a read-only file: %q", got)
	}
}

func TestDoubleClickSelectsWordTripleClickLine(t *testing.T) {
	e, _ := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("cfg := Config{Addr: șțăî}\nnext line")
	e.draw()
	// "Config" starts at column 7 of the text, which begins after the 5-column gutter.
	click(e, 5+9, 1)
	click(e, 5+9, 1)
	if got := buf.SelectedText(); got != "Config" {
		t.Fatalf("double click selected %q", got)
	}
	click(e, 5+9, 1)
	if got := buf.SelectedText(); got != "cfg := Config{Addr: șțăî}\n" {
		t.Fatalf("triple click selected %q", got)
	}
	// Diacritics count as letters.
	click(e, 5+21, 1)
	time.Sleep(multiClickTime + 50*time.Millisecond)
	click(e, 5+22, 1)
	click(e, 5+22, 1)
	if got := buf.SelectedText(); got != "șțăî" {
		t.Fatalf("double click on diacritics selected %q", got)
	}
}

func TestDragAfterDoubleClickExtendsByWords(t *testing.T) {
	e, _ := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("alpha beta gamma delta")
	e.draw()
	click(e, 5+7, 1) // in "beta"
	e.handleMouse(tcell.NewEventMouse(5+7, 1, tcell.Button1, 0))
	e.handleMouse(tcell.NewEventMouse(5+12, 1, tcell.Button1, 0)) // into "gamma"
	e.handleMouse(tcell.NewEventMouse(5+12, 1, tcell.ButtonNone, 0))
	if got := buf.SelectedText(); got != "beta gamma" {
		t.Fatalf("selected %q", got)
	}
}

func TestSlowClicksDoNotSelect(t *testing.T) {
	e, _ := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("alpha beta")
	e.draw()
	click(e, 5+7, 1)
	time.Sleep(multiClickTime + 50*time.Millisecond)
	click(e, 5+7, 1)
	if buf.selActive {
		t.Fatalf("two slow clicks selected %q", buf.SelectedText())
	}
}

func TestCRLFFilesKeepTheirLineEndings(t *testing.T) {
	e, s := newTestEditor(t)
	p := filepath.Join(e.root, "win.txt")
	writeFile(t, p, "one\r\ntwo\r\n")
	e.OpenFile(p)
	buf := e.currentBuffer()
	if buf.Content() != "one\ntwo\n" || !buf.crlf {
		t.Fatalf("content %q crlf=%v", buf.Content(), buf.crlf)
	}
	e.draw()
	if strings.Contains(screenRow(s, 1), "^M") || !strings.Contains(screenRow(s, 23), "CRLF") {
		t.Fatalf("row 1 %q, status %q", screenRow(s, 1), screenRow(s, 23))
	}
	buf.MoveEnd()
	typeKeys(e, "!")
	press(e, tcell.KeyCtrlS)
	if data, _ := os.ReadFile(p); string(data) != "one!\r\ntwo\r\n" {
		t.Fatalf("saved %q", data)
	}
	// Clicking CRLF switches the file to LF.
	x, y := findOnScreen(t, s, "CRLF")
	click(e, x, y)
	press(e, tcell.KeyCtrlS)
	if data, _ := os.ReadFile(p); string(data) != "one!\ntwo\n" {
		t.Fatalf("after switching to LF: %q", data)
	}
}

func TestMixedLineEndingsAreLeftAlone(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "mixed.txt")
	writeFile(t, p, "a\r\nb\nc")
	e.OpenFile(p)
	buf := e.currentBuffer()
	if buf.crlf || buf.Content() != "a\r\nb\nc" {
		t.Fatalf("crlf=%v content %q", buf.crlf, buf.Content())
	}
	press(e, tcell.KeyCtrlS)
	if data, _ := os.ReadFile(p); string(data) != "a\r\nb\nc" {
		t.Fatalf("saved %q", data)
	}
}

func TestCtrlPCommands(t *testing.T) {
	e, s := newTestEditor(t)
	press(e, tcell.KeyCtrlP)
	findOnScreen(t, s, "> commands")
	typeKeys(e, ">")
	findOnScreen(t, s, "COMMANDS")
	findOnScreen(t, s, "Ctrl+E")
	if got := e.finder.results[0].path; got != "Save" {
		t.Fatalf("first command %q", got)
	}
	typeKeys(e, "theme: oce")
	if got := e.finder.results[0].path; got != "Theme: ocean" {
		t.Fatalf("best match %q", got)
	}
	press(e, tcell.KeyEnter)
	if e.cfg.Theme != "ocean" || e.mode != ModeEdit {
		t.Fatalf("theme %q mode %v", e.cfg.Theme, e.mode)
	}
	// The theme in force is marked.
	press(e, tcell.KeyCtrlP)
	typeKeys(e, ">theme")
	findOnScreen(t, s, "● current")
	press(e, tcell.KeyEscape)
	// A command that opens a dialog.
	press(e, tcell.KeyCtrlP)
	typeKeys(e, ">go to")
	press(e, tcell.KeyEnter)
	if e.mode != ModeDialog || e.dlg.title != "Go to line" {
		t.Fatalf("mode %v dialog %+v", e.mode, e.dlg)
	}
}

func TestCtrlPCommandSetsCRLF(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "a.txt")
	writeFile(t, p, "x\ny\n")
	e.OpenFile(p)
	press(e, tcell.KeyCtrlP)
	typeKeys(e, ">crlf\n")
	press(e, tcell.KeyCtrlS)
	if data, _ := os.ReadFile(p); string(data) != "x\r\ny\r\n" {
		t.Fatalf("saved %q", data)
	}
}

func allZero(b []byte) bool {
	for _, c := range b[:cap(b)] {
		if c != 0 {
			return false
		}
	}
	return true
}

func TestPasswordsAreWipedAfterUse(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "n.ednx")
	e.OpenFile(p)
	typeKeys(e, "x")
	press(e, tcell.KeyCtrlS)
	first := e.dlg
	typeKeys(e, "pässwörd\n")
	second := e.dlg
	typeKeys(e, "pässwörd\n")
	if !allZero(first.pw) || !allZero(second.pw) {
		t.Fatalf("password left in memory: %q / %q", first.pw[:cap(first.pw)], second.pw[:cap(second.pw)])
	}
	if string(e.currentBuffer().password) != "pässwörd" {
		t.Fatal("the open file should keep its password for Ctrl+S")
	}

	// Unlocking: a wrong try and the right one are both wiped from the field.
	e2, _ := newTestEditor(t)
	writeEncrypted(t, filepath.Join(e2.root, "s.ednx"), "x", "right")
	e2.OpenFile(filepath.Join(e2.root, "s.ednx"))
	d := e2.dlg
	typeKeys(e2, "wrong\n")
	if !allZero(d.pw) {
		t.Fatalf("wrong password left in the field: %q", d.pw[:cap(d.pw)])
	}
	typeKeys(e2, "right\n")
	if !allZero(d.pw) {
		t.Fatalf("password left in the unlock field: %q", d.pw[:cap(d.pw)])
	}
	// Closing eden wipes the passwords of open files.
	kept := e2.currentBuffer().password
	e2.Close()
	if !allZero(kept) {
		t.Fatal("Close did not wipe the file's password")
	}
}

// writeV1 writes an .ednx file in the old format (eden 0.6–0.7.1).
func writeV1(t *testing.T, path, content, pw string) {
	t.Helper()
	salt, nonce := make([]byte, 32), make([]byte, 12)
	key := argon2.IDKey([]byte(pw), salt, 3, 64*1024, 4, 32)
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	out := append([]byte("EDNX"), 1)
	out = append(out, salt...)
	out = append(out, nonce...)
	if err := os.WriteFile(path, gcm.Seal(out, nonce, []byte(content), nil), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOldEncryptedFilesUpgradeWhenSaved(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(e.root, "old.ednx")
	writeV1(t, p, "from 0.7.1", "pw")
	e.OpenFile(p)
	typeKeys(e, "pw\n")
	if got := e.currentBuffer().Content(); got != "from 0.7.1" {
		t.Fatalf("v1 file opened as %q", got)
	}
	data, _ := os.ReadFile(p)
	if crypto.Version(data) != 1 {
		t.Fatal("opening alone should not rewrite the file")
	}
	typeKeys(e, "!")
	press(e, tcell.KeyCtrlS)
	data, _ = os.ReadFile(p)
	if crypto.Version(data) != 2 {
		t.Fatalf("saved as version %d, want 2", crypto.Version(data))
	}
	if got := decryptFile(t, p, "pw"); got != "!from 0.7.1" {
		t.Fatalf("v2 file holds %q", got)
	}
}
