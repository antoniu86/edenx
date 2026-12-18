package editor

import (
	"os"
	"path/filepath"
	"testing"
)

func noTempFilesLeft(t *testing.T, dir string, want int) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != want {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("folder holds %v, want %d entries", names, want)
	}
}

func TestWriteFileAtomicNewFileMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "s.ednx")
	if err := writeFileAtomic(p, []byte("x"), 0600, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v, want 0600", info.Mode().Perm())
	}
	noTempFilesLeft(t, dir, 1)
}

func TestWriteFileAtomicKeepsExistingMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0640); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p, []byte("new"), 0644, 0777); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	info, _ := os.Stat(p)
	if string(data) != "new" || info.Mode().Perm() != 0640 {
		t.Fatalf("got %q mode %v", data, info.Mode().Perm())
	}
	noTempFilesLeft(t, dir, 1)
}

func TestWriteFileAtomicFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.txt")
	link := filepath.Join(dir, "link.txt")
	os.WriteFile(target, []byte("old"), 0644)
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks not available:", err)
	}
	if err := writeFileAtomic(link, []byte("new"), 0644, 0777); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link was replaced by a plain file")
	}
	if data, _ := os.ReadFile(target); string(data) != "new" {
		t.Fatalf("target holds %q", data)
	}
	noTempFilesLeft(t, dir, 2)
}

func TestWriteFileAtomicRefusesDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileAtomic(dir, []byte("x"), 0644, 0777); err == nil {
		t.Fatal("writing over a folder did not fail")
	}
}

func TestWriteFileAtomicMissingFolder(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope", "a.txt")
	err := writeFileAtomic(p, []byte("x"), 0644, 0777)
	if err == nil || err.Error() != "folder "+filepath.Dir(p)+" does not exist" {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteFileAtomicTightensEncrypted(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "old.ednx")
	os.WriteFile(p, []byte("old"), 0644)
	os.Chmod(p, 0644) // as written by eden 0.6
	if err := writeFileAtomic(p, []byte("new"), 0600, 0600); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v, want 0600", info.Mode().Perm())
	}
}
