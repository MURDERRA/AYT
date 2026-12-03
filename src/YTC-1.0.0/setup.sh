#!/usr/bin/env fish
# AYT setup script - run once after cloning
# Requires: go, yt-dlp, mpv, chafa (optional, for symbol fallback)

echo "Setting up AYT..."

# Install chafa for symbol-mode thumbnails (fallback when sixel not available)
if not command -q chafa
    echo "Install chafa for thumbnail support: sudo pacman -S chafa"
end

# Install mpv if needed
if not command -q mpv
    echo "Install mpv: sudo pacman -S mpv"
end

# Install yt-dlp if needed
if not command -q yt-dlp
    echo "Install yt-dlp: sudo pacman -S yt-dlp"
end

# Download Go dependencies
go mod download
go mod tidy

echo ""
echo "Build with:   make build"
echo "Install with: make install"
echo "Run with:     make run"
echo ""
echo "Note: For Sixel thumbnails, use foot or wezterm terminal."
echo "      Hyprland default foot terminal supports Sixel natively."
