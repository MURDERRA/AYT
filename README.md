# ytc — YouTube TUI Client

A fast, keyboard-driven terminal UI for YouTube built in Go.
Search videos, browse your history, playlists and subscriptions,
play via mpv with a live overlay, view comments, and like/dislike — all from the terminal.

```
┌────┬──────────────────────────────────────────────────────────┐
│    │ Search...                                                 │
│(m) ├──────────────────────────────────┬───────────────────────┤
│e   │ > Video title              5:23  │ [thumbnail]           │
│n   │   Another video           12:01  │ Video title           │
│u   │   One more result          3:45  │ Channel name          │
│    │                                  │ 1.2M views · 5:23     │
│    │                                  │                       │
│    │  ✓ all results loaded            │ Enter play · q qual.  │
└────┴──────────────────────────────────┴───────────────────────┘
```

## Features

- **Search** — full-text YouTube search with infinite scroll (loads more as you scroll)
- **Sidebar** (`m`) — History, Watch Later, Liked Videos, Playlists, Subscriptions
- **Thumbnails** — Sixel (foot/wezterm) or Unicode symbols via chafa
- **Playback** — mpv opens its own window; terminal shows a live overlay:
  - Color progress bar with current / total time
  - Resolution, bitrate, playback speed
  - Quality picker (`q`) — changes on-the-fly via mpv IPC, no restart needed
- **Comments** (`c`) — scrollable comment list while the video plays
- **Likes / Dislikes** — counts shown in overlay; like with `l`, dislike with `d`
  (dislikes via [Return YouTube Dislike](https://returnyoutubedislike.com))
- **Playlists** — play single video or the whole queue with `P`
- **Auth** — reads cookies from your browser; no API key required

## Dependencies

| Package | Purpose | Min version |
|---------|---------|-------------|
| `mpv` | Video / audio playback | any recent |
| `yt-dlp` | Stream URLs, metadata, comments | **≥ 2026.11.23** |
| `chafa` | Terminal thumbnail rendering | any recent |

> ⚠ **yt-dlp version matters:** with yt-dlp older than `2026.11.23` YouTube rejects
> stream-URL extraction (`yt-dlp -g`) with `The page needs to be reloaded` /
> `Sign in to confirm you're not a bot`, and video playback in ytc fails with
> `yt-dlp: exit status 1`. Update with:
>
> ```bash
> yt-dlp -U          # pip / standalone binary
> sudo pacman -S yt-dlp   # or your package manager
> ```

ytc checks the yt-dlp version at startup and shows a warning in the UI if it is outdated.

Optional: `firefox`, `chromium`, `brave`, etc. — for cookie-based authentication.

## Installation

### Arch Linux (AUR)

```bash
yay -S ytc
```

Or manually:

```bash
git clone https://aur.archlinux.org/ytc.git
cd ytc && makepkg -si
```

### Debian / Ubuntu

Install dependencies:

```bash
sudo apt install golang-go mpv yt-dlp chafa
```

Build and install:

```bash
git clone https://github.com/YOUR_USERNAME/ytc
cd ytc
go mod download
make build
sudo install -Dm755 build/ytc /usr/local/bin/ytc
```

Build a `.deb` package:

```bash
sudo apt install debhelper devscripts
cd ytc
dpkg-buildpackage -us -uc -b
sudo dpkg -i ../ytc_*.deb
```

### Fedora / RHEL / Rocky Linux

Install dependencies:

```bash
sudo dnf install golang mpv yt-dlp chafa
```

Build and install:

```bash
git clone https://github.com/YOUR_USERNAME/ytc
cd ytc
go mod download
make build
sudo install -Dm755 build/ytc /usr/local/bin/ytc
```

Build an RPM:

```bash
sudo dnf install rpm-build
mkdir -p ~/rpmbuild/{SOURCES,SPECS}
cp packaging/ytc.spec ~/rpmbuild/SPECS/
# Create source tarball:
git archive --prefix=ytc-1.0.0/ -o ~/rpmbuild/SOURCES/ytc-1.0.0.tar.gz HEAD
rpmbuild -ba ~/rpmbuild/SPECS/ytc.spec
sudo rpm -i ~/rpmbuild/RPMS/x86_64/ytc-*.rpm
```

### Building with fpm (alternative)

fpm can be used to create .deb and .rpm packages without needing distro-specific tooling.

Install fpm (Ruby gem):

```bash
gem install fpm
```

Build a .deb package:

```bash
# Build the binary first
make build
# Determine version (uses git describe)
VERSION=$(git describe --tags --always --dirty 2>/dev/null | sed 's/^v//')
mkdir -p ytc-$VERSION/usr/bin
cp build/ytc ytc-$VERSION/usr/bin/
fpm -s dir -t deb \
  -n ytc \
  -v $VERSION \
  --license MIT \
  --url https://github.com/YOUR_USERNAME/ytc \
  --description "YouTube TUI client" \
  --depends mpv \
  --depends yt-dlp \
  --depends chafa \
  --recommends firefox \
  --recommends chromium \
  ytc-$VERSION/usr/bin/ytc=/usr/bin/ytc
```

Build an .rpm package:

```bash
# (same staging as above)
fpm -s dir -t rpm \
  -n ytc \
  -v $VERSION \
  --license MIT \
  --url https://github.com/YOUR_USERNAME/ytc \
  --description "YouTube TUI client" \
  --depends mpv \
  --depends yt-dlp \
  --depends chafa \
  --recommends firefox \
  --recommends chromium \
  ytc-$VERSION/usr/bin/ytc=/usr/bin/ytc
```

Note for fish shell users: replace `$(command)` with `(command)` and use `set -l VERSION ...` instead of `VERSION=$(...)`.

### From source

```bash
git clone https://github.com/YOUR_USERNAME/ytc
cd ytc
go mod download
make install        # installs to ~/.local/bin/ytc
```

Requires Go 1.21+.

## Configuration

`~/.config/ytc/config.yaml`:

```yaml
browser: firefox        # Browser for cookie auth: firefox, chrome, chromium, brave, edge
window_mode: true       # true = mpv opens its own window; false = inline (--vo=tct)
audio_only: false
kitty_graphics: false   # true = Sixel thumbnails; false = chafa symbols
quality_idx: 0          # Default quality index (see table below)
max_results: 50
mpv_args: []            # Extra flags passed to mpv
```

### Quality presets

| Index | Label |
|-------|-------|
| 0 | Auto (best available) |
| 1 | 4K (2160p) |
| 2 | 2K (1440p) |
| 3 | HD (1080p) |
| 4 | HD (720p) |
| 5 | SD (480p) |
| 6 | SD (360p) |
| 7 | Audio only |

## Usage

```bash
ytc
```

Start typing to search. Press `Enter` to run the search, `↓` to move to results.

### Keybindings

#### Search

| Key | Action |
|-----|--------|
| `Enter` | Run search |
| `↓` | Move to results |
| `Esc` | Open action menu |
| `m` (click strip) | Toggle sidebar |

#### Results

| Key | Action |
|-----|--------|
| `↑↓` / `j k` | Navigate |
| `Enter` / `p` | Play video |
| `Tab` | Open as playlist |
| `q` | Quality picker |
| `/` | New search |
| `m` | Sidebar |
| `Esc` | Action menu |

#### Playback overlay

| Key | Action |
|-----|--------|
| `Space` | Pause / Resume |
| `q` | Quality picker (applies live via IPC) |
| `l` | Like |
| `d` | Dislike |
| `c` | Comments |
| `Esc` | Stop playback and return |

#### Comments

| Key | Action |
|-----|--------|
| `↑↓` / `j k` | Scroll |
| `g` / `G` | First / Last comment |
| `Esc` / `q` / `c` | Close |

#### Playlist

| Key | Action |
|-----|--------|
| `↑↓` / `j k` | Navigate |
| `Enter` / `p` | Play from here |
| `P` | Play all from current position |
| `Esc` / `q` | Back |

#### Sidebar (`m`)

| Key | Action |
|-----|--------|
| `↑↓` | Switch tabs |
| `Enter` / `→` | Focus content |
| `Tab` | Next tab |
| `Backspace` | Back (inside playlist) |
| `m` / `Esc` | Close |

## Thumbnail support

| Terminal | Protocol |
|----------|----------|
| foot | Sixel ✓ |
| WezTerm | Sixel ✓ |
| kitty | Symbols (auto-detected by chafa) |
| Alacritty | Symbols |
| Any | Symbols via chafa |

Enable Sixel: set `kitty_graphics: true` in config, or toggle via `s` → Preview.

## Authentication

ytc reads cookies directly from your browser — no API keys or OAuth flow needed.

Set `browser: firefox` (or `chrome`, `chromium`, `brave`, `edge`) in config.
You must be logged in to YouTube in that browser.

Unlocks:
- Watch history
- Watch Later / Liked Videos
- Your playlists
- Subscriptions with channel list
- Liking / disliking videos

## License

[MIT](LICENSE)
