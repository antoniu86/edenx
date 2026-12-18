# EdenX

A fast, minimal terminal text editor with built-in encrypted file support.

**Website:** https://edenx.dev

## Features

- Encrypted file format (`.ednx`) — AES-256-GCM + Argon2id, saved in three short steps
  with a password strength meter; optionally deletes the plain original
- Open files and switch tabs with `Ctrl+P` (fuzzy search, open tabs, recent files — never encrypted ones);
  type `>` there for every command
- File list sidebar (`Ctrl+B`)
- Syntax highlighting — Go, Python, JS/TS, Rust, C/C++, Ruby, PHP, HTML, XML, CSS/SCSS, JSON, YAML, TOML, Markdown, Shell, Makefile
- Find and replace box with regex, match case and capture groups (`$1`)
- Tabs, a status bar that always shows what the keyboard is doing (EDIT, FIND, ENCRYPT …)
- 8 color themes (including terminal default inheritance)
- Soft wrap at word boundaries, auto-indent, tab stops, wide characters (CJK, emoji)
- Mouse — click, double-click a word, triple-click a line, drag to select, scroll, click tabs and buttons
- Windows (CRLF) line endings kept as they are, shown in the status bar
- Undo / redo word by word, no step limit; a paste or a Replace all is one step
- Bracketed paste, system clipboard (macOS, Wayland, X11, OSC 52 over SSH)
- Safe saves (temp file + rename); encrypted files are always private (0600)
- Notices when another program changes or deletes an open file: untouched files reload,
  edited ones get a warning bar (Reload / Keep mine), and saving over a newer file asks first
- Read-only mode (`-r` flag or `F3` toggle)

## Install

**Download:** each [release](https://github.com/antoniu86/edenx/releases) has `eden` for Linux
(amd64, arm64) and macOS (Apple, Intel), with `SHA256SUMS`. On a Mac, a file downloaded with a
browser is blocked until you run `xattr -d com.apple.quarantine eden` (the binaries aren't signed).

**With Go 1.22 or newer:**
```bash
go install edenx.dev/eden@latest
```

**From source (Linux, macOS):**
```bash
git clone https://github.com/antoniu86/edenx
cd edenx
make && sudo make install     # PREFIX=/usr/local by default
```

**Debian/Ubuntu (.deb):**
```bash
make deb
sudo apt install ./eden_0.7.2_amd64.deb
```

**On a Mac:** keys with Alt need the Option key to act as Alt. In Terminal.app turn on
Settings → Profiles → Keyboard → "Use Option as Meta key"; in iTerm2 set Settings → Profiles →
Keys → "Left Option key" to "Esc+". Without it, `Ctrl+P` still switches tabs, and you can click them.

## Usage

```bash
eden                      # open empty buffer
eden file.txt             # open plain text file
eden notes.ednx           # open encrypted file (prompts for password)
eden --theme dark file    # override theme
eden -r file.txt          # open in read-only mode
eden --help               # show all options and shortcuts
```

## Shortcuts

`F1` in the editor shows them all.

### Files

| Key | Action |
|---|---|
| `Ctrl+P` | Open a file or switch tab |
| `Ctrl+P`, then `>` | Every command (themes, line endings, Save as…) |
| `Ctrl+B` | File list (sidebar) |
| `<` / `>` in the file list | Narrower / wider (or drag its border) |
| `Ctrl+S` | Save |
| `Ctrl+L` | Reload the file from disk |
| `Ctrl+E` | Save encrypted (`.ednx`) / change password |
| `Ctrl+N`, `Ctrl+T` | New tab |
| `Ctrl+W` | Close tab |
| `Alt+←` / `Alt+→` | Previous / next tab (or `Ctrl+P`) |
| `Ctrl+Q` | Quit |

### Edit

| Key | Action |
|---|---|
| `Ctrl+Z` / `Ctrl+Y` | Undo / Redo |
| `Shift+Arrow` | Select (or drag with the mouse) |
| Double-click / triple-click | Select a word / the line |
| `Ctrl+A` | Select all |
| `Ctrl+C` / `Ctrl+X` / `Ctrl+V` | Copy / cut / paste |
| `Ctrl+D` | Duplicate line |
| `Ctrl+K` | Delete to end of line |
| `Alt+↑` / `Alt+↓` | Move line up / down |

### Move

| Key | Action |
|---|---|
| `Ctrl+←` / `Ctrl+→` | Word left / right |
| `Home` / `End` | Start / end of line |
| `PgUp` / `PgDn` | Page up / down |
| `Ctrl+J` | Go to line |

### Find and replace

| Key | Action |
|---|---|
| `Ctrl+F` | Find |
| `Ctrl+R` | Find and replace |
| `Enter` / `↓`, `↑` | Next / previous match |
| `Tab` | Switch between Find and With |
| `Enter` in With | Replace this match |
| `Ctrl+A` | Replace all |
| `Alt+C` | Match case on / off |
| `Alt+R` | Regex on / off (`$1`, `$2` in With) |

### View

| Key | Action |
|---|---|
| `F1` | Keys |
| `F2` | Next color theme |
| `F3` | Read-only on / off |

## Encrypted files (.ednx)

`Ctrl+E` saves a file encrypted with a password; opening it asks for the password.

- The text is encrypted with AES-256-GCM. The key comes from the password through Argon2id
  (3 passes, 64 MiB), with a new random salt and nonce on every save.
- Format version 2 (eden 0.7.2+) stores the Argon2 settings in the file and authenticates the
  whole header, so changing any byte of the file makes it refuse to open. Version 1 files (eden
  0.6–0.7.1) still open, and are written as version 2 the next time you save them; older eden
  can't open version 2 files.
- The password is never written to disk. eden keeps it in memory while the file is open (so
  `Ctrl+S` doesn't ask again) and overwrites it with zeros when the tab closes or eden quits;
  password fields and derived keys are wiped too. This is best effort: Go may copy memory behind
  the scenes, and the terminal itself saw what you typed.
- Encrypted files are saved readable by you only (0600) and never appear in the recent-files list.

## Config

`~/.config/eden/config.json`:
```json
{
  "theme": "dark"
}
```

Themes: `default`, `monokai`, `ocean`, `solarized`, `rose`, `green`, `dark`, `light`

Recently opened files are listed in `~/.config/eden/recent.json` (encrypted files never are).

File list width: `sidebar_width` (columns). Left out, it follows the window (about a
quarter, 24–40 columns); dragging the border or pressing `<` / `>` in the list sets it.

Tab behaviour:
- `tab_width` — visual width of a tab / spaces inserted (default: `4`)
- `expand_tabs` — insert spaces instead of `\t` on Tab key (default: `true`)

## Build for all platforms

```bash
make release
# Produces: dist/eden-linux-amd64, eden-linux-arm64, eden-darwin-arm64, ...
```

## License

MIT — see [LICENSE](LICENSE).
