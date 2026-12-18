package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"edenx.dev/eden/internal/config"
	"edenx.dev/eden/internal/crypto"
	"github.com/gdamore/tcell/v2"
)

func newTestEditor(t *testing.T) (*Editor, tcell.SimulationScreen) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // never touch the real config
	s := tcell.NewSimulationScreen("UTF-8")
	e, err := newWithScreen(config.Default(), s)
	if err != nil {
		t.Fatal(err)
	}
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
	}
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

func TestNewEncryptedFileSavesEncrypted(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "notes.ednx")
	if err := e.OpenFile(p); err != nil {
		t.Fatal(err)
	}
	typeKeys(e, "secret ș")
	press(e, tcell.KeyCtrlS)
	if e.mode != ModePasswordPrompt {
		t.Fatalf("mode %v, want password prompt", e.mode)
	}
	typeKeys(e, "pässwörd\npässwörd\n")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := crypto.Decrypt(data, "pässwörd")
	if err != nil || string(plain) != "secret ș" {
		t.Fatalf("decrypt: %q, %v", plain, err)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0600 {
		t.Fatalf("encrypted file mode %v, want 0600", info.Mode().Perm())
	}
}

func TestPasswordPromptBackspaceIsPerCharacter(t *testing.T) {
	e, _ := newTestEditor(t)
	p := filepath.Join(t.TempDir(), "n.ednx")
	e.OpenFile(p)
	typeKeys(e, "x")
	press(e, tcell.KeyCtrlS)
	typeKeys(e, "pwș")
	press(e, tcell.KeyBackspace2)
	if e.promptInput != "pw" {
		t.Fatalf("prompt %q, want %q", e.promptInput, "pw")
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

func TestPasteIntoSearchPrompt(t *testing.T) {
	e, _ := newTestEditor(t)
	e.currentBuffer().SetContent("alpha beta\nbeta")
	press(e, tcell.KeyCtrlF)
	e.handlePaste(tcell.NewEventPaste(true))
	typeKeys(e, "beta")
	e.handlePaste(tcell.NewEventPaste(false))
	if e.searchTerm != "beta" || len(e.matches) != 2 {
		t.Fatalf("search %q, %d matches", e.searchTerm, len(e.matches))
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

func TestReplaceAllIsOneUndoFromKeys(t *testing.T) {
	e, _ := newTestEditor(t)
	buf := e.currentBuffer()
	buf.SetContent("a a a")
	press(e, tcell.KeyCtrlR)
	typeKeys(e, "a")
	press(e, tcell.KeyEnter)
	typeKeys(e, "ș")
	// 'a' in the replace field means "replace all" once there are matches,
	// so build the replacement before pressing it.
	typeKeys(e, "a")
	if got := buf.Content(); got != "ș ș ș" {
		t.Fatalf("content %q", got)
	}
	buf.Undo()
	if got := buf.Content(); got != "a a a" {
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
