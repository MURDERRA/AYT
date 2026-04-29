package cookies

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// browserExecutable maps browser name aliases to their binary names.
// Supports firefox-beta, firefox-nightly, chrome-dev, chromium, brave, etc.
var browserExecutable = map[string]string{
	"firefox":         "firefox",
	"firefox-beta":    "firefox-beta",
	"firefox-nightly": "firefox-nightly",
	"firefox-esr":     "firefox-esr",
	"chrome":          "google-chrome",
	"chrome-stable":   "google-chrome-stable",
	"chrome-dev":      "google-chrome-unstable",
	"chrome-beta":     "google-chrome-beta",
	"chromium":        "chromium",
	"chromium-dev":    "chromium-dev",
	"brave":           "brave-browser",
	"edge":            "microsoft-edge",
	"vivaldi":         "vivaldi",
	"opera":           "opera",
}

// BrowserArg returns the yt-dlp --cookies-from-browser argument value for a given browser alias.
// yt-dlp accepts: firefox, chrome, chromium, brave, opera, edge, vivaldi, safari, etc.
// For variants like firefox-beta, we use the base name (firefox) since yt-dlp handles profile detection.
func BrowserArg(browser string) string {
	lower := strings.ToLower(strings.TrimSpace(browser))
	// yt-dlp --cookies-from-browser accepts base browser names
	for _, base := range []string{"firefox", "chrome", "chromium", "brave", "edge", "opera", "vivaldi", "safari"} {
		if strings.HasPrefix(lower, base) {
			return base
		}
	}
	return lower
}

// ExtractToFile runs yt-dlp to export fresh cookies from the user's browser
// into a Netscape-format cookies.txt file, and returns the path to that file.
// The caller is responsible for removing the file after use.
func ExtractToFile(browser, cookiesDir string) (string, error) {
	if err := os.MkdirAll(cookiesDir, 0o700); err != nil {
		return "", fmt.Errorf("creating cookies dir: %w", err)
	}

	outPath := filepath.Join(cookiesDir, fmt.Sprintf("yt_cookies_%d.txt", time.Now().UnixNano()))

	browserArg := BrowserArg(browser)
	// yt-dlp can write cookies it extracted to a file when combined with --cookies
	// We use a dummy no-op URL to just dump cookies without downloading anything
	cmd := exec.Command(
		"yt-dlp",
		"--cookies-from-browser", browserArg,
		"--cookies", outPath,
		"--skip-download",
		"--quiet",
		"https://www.youtube.com",
	)

	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		// Non-fatal: yt-dlp might fail if no browser session exists, but the file
		// might still have been partially written. Only error if file doesn't exist.
		if _, statErr := os.Stat(outPath); statErr != nil {
			return "", fmt.Errorf("extracting cookies from %s: %w", browser, err)
		}
	}

	return outPath, nil
}

// Cleanup removes a cookie file created by ExtractToFile.
func Cleanup(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}
