package cookies

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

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

// BrowserArg returns the yt-dlp --cookies-from-browser argument for a browser alias.
func BrowserArg(browser string) string {
	lower := strings.ToLower(strings.TrimSpace(browser))
	for _, base := range []string{"firefox", "chrome", "chromium", "brave", "edge", "opera", "vivaldi", "safari"} {
		if strings.HasPrefix(lower, base) {
			return base
		}
	}
	return lower
}

// ExtractToFile exports cookies from the browser into a Netscape-format file.
// The caller is responsible for removing the file after use.
func ExtractToFile(browser, cookiesDir string) (string, error) {
	if err := os.MkdirAll(cookiesDir, 0o700); err != nil {
		return "", fmt.Errorf("creating cookies dir: %w", err)
	}
	outPath := filepath.Join(cookiesDir, fmt.Sprintf("yt_cookies_%d.txt", time.Now().UnixNano()))
	browserArg := BrowserArg(browser)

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

// Ensure browserExecutable is used to avoid "declared and not used" error.
var _ = browserExecutable
