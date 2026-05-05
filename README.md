# TuiTube

Another one TUI for YouTube. But! It supports images and playlist playing! It uses cookies for searching & playing videos, but it doesn't send them anywhere (code is in front of you), so there's nothing to worry about.

## Dependencies

Arch linux

```sh
sudo pacman -S go mpv yt-dlp chafa
```

Debian/Ubuntu

```sh
sudo apt update
sudo apt install golang-go mpv yt-dlp chafa
```

`chafa` is used for preview rendring if sixels doesn't work

## Installation

```fish
go mod download
make install   # → ~/.local/bin/ayt
```

## Usage

```fish
ayt
```

## Controls

| Key                   | Action                                 |
| --------------------- | -------------------------------------- |
| `Enter` / `p`         | Play selected video                    |
| `↑` / `↓` / `j` / `k` | Navigation                             |
| `Tab`                 | Open search results as playlist        |
| `P`                   | Play entire playlist from current item |
| `s`                   | Settings                               |
| `q` / `Ctrl+C`        | Quit                                   |
| `Esc`                 | Back                                   |

## Settings (key `s`)

- **Window Mode** — separate mpv window (recommended) or inline via `--vo=tct`
- **Audio Only** — audio only mode
- **Preview** — sixel (native images) or symbols (ASCII via chafa)
- **Browser** — browser for YouTube cookie authentication

## Preview (Sixel)

Sixel support:

- **foot** (default Hyprland terminal) ✓
- **WezTerm** ✓
- **mlterm** ✓

Kitty and Alacritty — **do not support** Sixel. For them, chafa symbols fallback is used.

## Why TUI hangs when exiting mpv

The problem was that `yt-dlp` was called **inside** `tea.ExecProcess` —
this blocked the TUI while resolving stream URL (minutes).

**Fix**: stream URL is resolved beforehand in a background goroutine (`tea.Cmd`),
and `tea.ExecProcess` receives an already-ready URL and launches mpv instantly.

## Config

`~/.config/ayt/config.yaml`:

```yaml
browser: firefox        # browser for YouTube cookies
audio_only: false
window_mode: true       # true = separate window, false = inline (--vo=tct)
kitty_graphics: false   # true = Sixel preview, false = chafa symbols
max_results: 20
mpv_args: []
```
