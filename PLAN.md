# EdenX — where it stands and what to do next

Written 18 Dec 2026 after reading all of the code (v0.6.0, 11 commits, about 3,300 lines of Go)
and running it in a terminal.

## What it is

`eden` is a terminal text editor in Go (tcell). Its one unusual feature is the `.ednx` format:
a file encrypted with AES-256-GCM, with the key made from a password by Argon2id.
Around that it has tabs, syntax colours for 16 languages, search and replace with regex,
a file navigator, 8 themes, mouse clicks and wheel, undo/redo, read-only mode and a help overlay.

The code is tidy and easy to follow: `editor.go` (state), `buffer.go` (text and editing),
`keys.go` (one handler per mode), `render.go` (drawing), plus small files for syntax, search,
themes, brackets, mouse and navigator. `go vet` is clean. There are no tests and no CI.

## Bugs found (checked by running it)

1. **Typing any non-ASCII letter corrupts the file.** The cursor column counts bytes, but typing
   moves it one byte and Backspace/Delete/←/→ remove or skip one byte. Typing ` // șțăî` and
   saving wrote broken bytes to disk. Every Romanian diacritic, accent or emoji does this.
2. **`eden newfile.txt` refuses to start** ("no such file or directory") instead of opening an
   empty buffer that is saved to that name.
3. **Pasting from the terminal breaks indentation.** Bracketed paste is not turned on, so pasted
   text arrives as typed keys and auto-indent adds indentation on every line (a "staircase").
   Each pasted character is also its own undo step.
4. **Undo keeps only the last 100 keystrokes**, one character each, and every keystroke copies
   the whole file. On a large file this is slow and uses a lot of memory.
5. **Copy/paste only works with xclip or xsel** (Linux X11). Nothing on macOS (pbcopy),
   Wayland (wl-copy) or over SSH (OSC 52).
6. **Saves are not atomic.** A crash or a full disk mid-write leaves a half-written file; for an
   `.ednx` that means the secret is lost. Encrypted files are also written with mode 0644
   (readable by other users of the machine) instead of 0600.
7. Smaller ones:
   - `Ctrl+I` is the same key as Tab in terminals, so "Ctrl+I case" in replace mode does nothing.
   - Tabs always draw as 4 spaces instead of jumping to the next tab stop.
   - Wide characters (CJK, emoji) take two cells but are counted as one, so the cursor drifts.
   - CRLF files show a stray `\r` at the end of every line.
   - Help overlay hardcodes "v0.6.0" instead of the build's version.
   - Every frame walks the whole file to place the cursor, and every drawn cell scans every search
     match: both slow down on big files.
   - Status bar pads by bytes, so a filename with diacritics shifts the right-hand side.

## Crypto review

Sound choices (AES-256-GCM, random 32-byte salt and 12-byte nonce, Argon2id 3 passes / 64 MB).
Worth fixing in a format version 2, while keeping version 1 readable:
- Store the Argon2 settings in the header, so they can be raised later without breaking old files.
- Authenticate the header (pass it as GCM additional data), so the version byte can't be changed.
- Passwords live in Go strings, which can't be wiped; the "zeroing" today only clears a copy.
  Keep them in byte slices end to end.

## Project housekeeping

- README says `git clone https://github.com/edenx/eden`, which doesn't exist; the Makefile module
  name doesn't match go.mod (`edenx.dev/eden`). The site says Go 1.21+, go.mod needs 1.22.
- No GitHub releases, so the only way to install is building from source.
  `go install edenx.dev/eden@latest` could work with one `<meta name="go-import">` tag on edenx.dev.
- No LICENSE file in the repo, though the README and site say MIT.
- `make deb` uses `sed -i` the GNU way, so it fails on macOS.

## Proposed order

**Phase 1 — make it safe to use (no visible changes).** DONE 18 Dec 2026 (staged, not committed).
- Bugs 1–6 fixed. The cursor moves by whole characters; undo records each change instead of
  copying the file, goes back word by word, has no 100-step cap, and a paste or a Replace all
  is one step. `eden newfile` opens an empty buffer (a new `*.ednx` asks for a password on save).
  Bracketed paste is on. The clipboard uses pbcopy/pbpaste on macOS, wl-copy on Wayland, then
  xclip/xsel, and OSC 52 over SSH or when no tool works. Saves go through a temp file and a
  rename, keep the file's permissions and symlinks, and encrypted files are always 0600.
- Also fixed on the way: tab stops, wide characters (CJK, emoji), control characters shown as
  `^M`, case-insensitive search offsets, prompts' Backspace on diacritics, tab-bar click
  positions, Up/Down keeping their column, scrolling cost (now depends on screen height, not
  file size: typing at the end of a 200k-line file is ~20× faster), line numbers past 9,999,
  help showing the real version.
- Tests: buffer, layout, safe save, crypto, and the editor driven on a simulated screen.
- Still open from the list above: Ctrl+I in replace mode, CRLF files (now visible as `^M`
  instead of hidden, but not converted), passwords in Go strings, search highlight cost with
  many matches, crypto format v2.

**Phase 2 — make it nicer to look at.** DONE 18 Dec 2026: direction C ("Panels") picked from the
canvas (https://claude.ai/artifact/BDSb7ZRC7diR2KuPLf7Gf8, row "C at 80×24"), with these changes:
sidebar hidden by default (Ctrl+B, needs 70 columns), Ctrl+P file finder replaces the old
navigator (Ctrl+N is now New tab), recent files never list encrypted files, no command list
yet, coloured mode label in the status bar, soft wrap at spaces with the indent kept.
- Built: tab bar with ◆ for encrypted files, ● for unsaved and a clickable ×; current-line
  highlight; status bar with mode label, file, language, position and key hints that drop out
  when narrow; find box at the top right (Enter next, ↑ previous, Tab to With, Enter replaces
  one, Ctrl+A all, Alt+C case, Alt+R regex; y/n/a are plain letters now; case-insensitive by
  default); dialogs for save as, replace?, encrypt (3 steps, strength meter, optional delete of
  the plain file), set/change password (Ctrl+E on an .ednx), unlock (wrong password keeps the
  dialog open; several encrypted files are asked in turn), close tab, quit (Save all / Don't
  save), go to line; Ctrl+S on an unlocked .ednx no longer asks about the password; dimmed
  background behind dialogs; mouse: click tabs/×/buttons/list rows, drag to select; F1 keys list.
- Colours for panels, fields and labels are derived from each theme, so all 8 themes work.

**Phase 3 — features that matter most for an editor people keep.**
Pick from: line endings and trailing-newline
handling; Save all; reopen where you left off; `.ednx` format v2; GitHub releases + `go install`;
CI with tests.

**Phase 4 — website.** BUILT 18 Dec 2026: direction A ("Dark terminal") picked from
https://claude.ai/artifact/BYbJKUeAtaPteQnjYweoDQ, with all 8 themes in a clickable switcher
(each shown with a different file). Real screenshots in docs/img (lossless WebP, made from
tmux captures), og-image.png, docs/eden/ go-import page so `go install edenx.dev/eden@latest`
works, robots.txt, sitemap.xml. Also: `make install`/`make deb` work on macOS (PREFIX,
DESTDIR), version 0.7.0, `go install` builds report their module version.
Live 18 Dec 2026; v0.7.0 tagged; `go install edenx.dev/eden@latest` checked (direct and via proxy.golang.org).

**v0.7.1** (18 Dec 2026): Ctrl+P lists open tabs first and flips between the last two (Mac has no
Alt for tab keys by default); file list width follows the window, can be dragged or set with
< and > (saved as sidebar_width), names cut in the middle, full path in the status bar.
On each release, bump VERSION in the Makefile (and the site's version) before tagging.

**File changed on disk** (18 Dec 2026, picked A + quiet reload): every 2 s eden checks open files.
Untouched ones reload by themselves (one undo step); edited ones get a bar above the text
(Reload ^L / Keep mine) and ⚠ on the tab; deleted ones say so and count as unsaved; saving over
a file changed since it was read asks first. Ctrl+L reloads any time (also in read-only).

**Batch for 0.7.2** (18 Dec 2026, choices: commands after >, keep CRLF, Linux+macOS downloads,
upgrade .ednx v1 on save): double-click word / triple-click line (drag extends by unit); Ctrl+P >
commands (incl. themes by name, line endings, Save as); CRLF files kept and shown, switchable;
passwords kept as bytes and wiped (fields, keys, tabs on close; best effort); .ednx v2 (Argon2
settings stored, header authenticated, unsafe settings refused, v1 read and upgraded on save);
GitHub Actions: tests on Linux+macOS for every push, release binaries + SHA256SUMS on v* tags
(checks Makefile VERSION matches the tag).
LICENSE (MIT, Temian Antoniu Mihai, 2026) added 18 Dec 2026; release archives include it.
