# TranslaTTY

TranslaTTY is a keyboard- and mouse-driven DeepL translator for the terminal. It is a Go port of [FluenTUI](https://github.com/fazaimron27/FluenTUI), built on Bubble Tea with a SQLite translation cache: repeated translations of the same text are served from the local database and never call DeepL again.

## Requirements

- Go 1.26 or newer to build
- A DeepL API key

Clipboard support works on macOS, Windows, and Linux (Wayland via the data-control protocol or X11) through `golang.design/x/clipboard` — no external clipboard tools such as `pbcopy`, `wl-copy`, or `xclip` are required. The build is pure Go: no CGo or C toolchain needed.

## Configuration

Create `$XDG_CONFIG_HOME/TranslaTTY/config.env` (or `~/.config/TranslaTTY/config.env` when `XDG_CONFIG_HOME` is unset):

```env
deepl_api_key = your-key-here
api_tier = free
default_source = auto
default_target = EN
formality = default
```

`deepl_api_key` is required; the other four keys are optional with these defaults: `api_tier = free` (also accepts `pro`), `default_source = auto` (or any DeepL source language code), `default_target = EN`, and `formality = default` (also accepts `formal` or `informal`). Keep `config.env` private (`chmod 600`) because it stores your API key; the app warns when its permissions are too open.

TranslaTTY creates `translattey.db` in the same directory and its schema on first startup. Successful translations are cached by source language, target language, source text, and formality, so cache hits never call DeepL or consume API credits.

## Run

```bash
go build -o bin/translattey ./cmd/translattey
./bin/translattey
```

Or install it onto your `PATH` with:

```bash
go install github.com/fazaimron27/TranslaTTY/cmd/translattey@latest
translattey
```

Run this in a real terminal emulator because the TUI requires a TTY.

`translattey version` prints the binary's version.

## Releases

Pushing a `v*` tag (e.g. `v0.0.1`) runs the GitHub Actions workflow, which
builds single binaries for linux/darwin/windows (amd64 + arm64) with
goreleaser and attaches them to a GitHub Release. The tag version is stamped
into the binary, so `translattey version` reports it.

## Keys

| Key | Action |
| --- | --- |
| `Tab` | Cycle focus Source, Translation, History |
| `Ctrl+T` | Translate from any pane |
| `Enter` | Translate while Source is focused |
| `Ctrl+L` | Open the language picker for the focused pane |
| `S` | Swap source and target outside source editing |
| `F` | Cycle formality outside source editing |
| `j` / `k`, arrows | Move through history |
| `c` | Copy focused text outside source editing |
| `Esc` | Quit; closes the language picker first when it is open |
| `Ctrl+C` | Quit |

Mouse input is enabled. Click Source, Translation, or History to move focus; scroll over a pane to move through long text, and over History to move its selected row. When Translation is focused, `j` / `k` and the arrow keys also scroll its content.

Press `Ctrl+L` to open the language picker for the focused pane. Type to filter by language code or name; use the arrow keys to move, `Enter` to select, and `Esc` to cancel.

## Language catalog sync

The DeepL language catalog lives in the `languages` table of the SQLite
database (seeded on first run from `internal/languages/catalog.go`). To
refresh it from the API, run:

```bash
translattey sync-languages
```

The command fetches the target and source languages from DeepL and replaces
the contents of the `languages` table; codes that DeepL lists only as targets
are flagged target-only. The compiled `catalog.go` is no longer rewritten by
the sync.

## Verify

```bash
make test          # or: go test ./...
go vet ./...
gofmt -l .         # should list nothing
CGO_ENABLED=0 go build ./...
```