package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"edenx.dev/eden/internal/config"
	"edenx.dev/eden/internal/editor"
)

// Version is set at build time via -ldflags "-X main.Version=...".
// Builds made with `go install edenx.dev/eden@vX.Y.Z` take it from the module.
var Version = "dev"

func init() {
	if Version != "dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = strings.TrimPrefix(info.Main.Version, "v")
	}
}

const helpText = `EdenX v%s — a fast, minimal terminal text editor with encrypted file support.
Author: Temian Antoniu Mihai <antoniu@temian.ro>
Website: https://edenx.dev

Usage:
  eden [options] [file ...]

Install:
  go install edenx.dev/eden@latest

Options:
  --theme NAME   Set colour theme: default, monokai, ocean, solarized, rose, green, dark, light
  -r, --readonly Open files in read-only mode

Keyboard Shortcuts:
  FILES
    Ctrl+P              Open a file or switch tab
    Ctrl+P, then >      Every command (themes, line endings, Save as…)
    Ctrl+B              File list (sidebar)
    Ctrl+S              Save
    Ctrl+L              Reload the file from disk
    Ctrl+E              Save encrypted (.ednx) / change password
    Ctrl+N, Ctrl+T      New tab
    Ctrl+W              Close tab
    Alt+← / Alt+→       Previous / next tab (or Ctrl+P)
    Ctrl+Q              Quit

  EDIT
    Ctrl+Z / Ctrl+Y     Undo / Redo
    Shift+Arrow         Select text (or drag with the mouse)
    Double-click        Select a word (triple-click: the line)
    Ctrl+A              Select all
    Ctrl+C / X / V      Copy / cut / paste
    Ctrl+D              Duplicate line
    Ctrl+K              Delete to end of line
    Alt+↑ / Alt+↓       Move line up / down

  MOVE
    Ctrl+← / Ctrl+→     Word left / right
    Home / End          Start / end of line
    PgUp / PgDn         Page up / down
    Ctrl+J              Go to line

  FIND
    Ctrl+F              Find
    Ctrl+R              Find and replace
    Enter / ↓, ↑        Next / previous match
    Tab                 Switch between Find and With
    Enter (in With)     Replace this match
    Ctrl+A              Replace all
    Alt+C               Match case on / off
    Alt+R               Regex on / off ($1 $2 in With)

  VIEW
    F1                  Keys
    F2                  Next colour theme
    F3                  Read-only on / off

Syntax Highlighting:
  Go, Python, JS/TS, Rust, C/C++, Ruby, PHP, HTML, XML,
  CSS/SCSS, JSON, YAML, TOML, Markdown, Shell, Makefile

Config (~/.config/eden/config.json):
  {"theme": "dark", "tab_width": 4, "expand_tabs": true}
`

func main() {
	themeFlag := flag.String("theme", "", "Theme: default, monokai, ocean, solarized, rose, green, dark, light")
	readonlyFlag := flag.Bool("r", false, "Open files in read-only mode")
	flag.BoolVar(readonlyFlag, "readonly", false, "Open files in read-only mode")
	flag.Usage = func() { fmt.Printf(helpText, Version) }
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		cfg = config.Default()
	}
	if *themeFlag != "" {
		cfg.Theme = *themeFlag
	}

	editor.Version = Version
	e, err := editor.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "eden: failed to start: %v\n", err)
		os.Exit(1)
	}
	defer e.Close()

	args := flag.Args()
	if len(args) > 0 {
		for _, f := range args {
			if err := e.OpenFile(f); err != nil {
				fmt.Fprintf(os.Stderr, "eden: %v\n", err)
				os.Exit(1)
			}
		}
	} else {
		e.NewEmptyBuffer()
	}
	if *readonlyFlag {
		e.MarkAllReadOnly()
	}

	if err := e.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "eden: %v\n", err)
		os.Exit(1)
	}
}
