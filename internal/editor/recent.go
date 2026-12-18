package editor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const maxRecent = 30

// recentFile is where the list of recently opened files is kept. Encrypted
// files are never written to it, so it can't give away their names.
func recentFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "eden", "recent.json")
}

func loadRecent() []string {
	p := recentFile()
	if p == "" {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	return list
}

func (e *Editor) saveRecent() {
	p := recentFile()
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return
	}
	data, _ := json.MarshalIndent(e.recent, "", "  ")
	_ = writeFileAtomic(p, data, 0600, 0600)
}

// addRecent puts a plain file at the top of the recent list.
func (e *Editor) addRecent(path string) {
	if strings.HasSuffix(path, ".ednx") {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	list := []string{abs}
	for _, p := range e.recent {
		if p != abs && len(list) < maxRecent {
			list = append(list, p)
		}
	}
	e.recent = list
	e.saveRecent()
}

// forgetRecent removes a file from the recent list (after it was deleted).
func (e *Editor) forgetRecent(path string) {
	abs, _ := filepath.Abs(path)
	var list []string
	for _, p := range e.recent {
		if p != abs {
			list = append(list, p)
		}
	}
	e.recent = list
	e.saveRecent()
}
