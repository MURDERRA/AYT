package thumbnail

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Renderer is responsible for converting a thumbnail URL into terminal art.
type Renderer struct {
	cacheDir    string
	useKitty    bool
	chafaWidth  int
	chafaHeight int
}

func New(cacheDir string, useKitty bool) *Renderer {
	return &Renderer{
		cacheDir:    cacheDir,
		useKitty:    useKitty,
		chafaWidth:  40,
		chafaHeight: 20,
	}
}

// Render downloads a thumbnail (with caching) and returns its terminal representation.
// Returns an empty string if rendering fails.
func (r *Renderer) Render(thumbnailURL string, widthCols, heightRows int) (string, error) {
	if thumbnailURL == "" {
		return "", nil
	}

	localPath, err := r.download(thumbnailURL)
	if err != nil {
		return "", err
	}

	if r.useKitty {
		return r.renderKitty(localPath, widthCols, heightRows)
	}
	return r.renderChafa(localPath, widthCols, heightRows)
}

func (r *Renderer) download(url string) (string, error) {
	if err := os.MkdirAll(r.cacheDir, 0o755); err != nil {
		return "", err
	}

	// Use URL hash as cache filename
	name := sanitizeURL(url) + ".jpg"
	path := filepath.Join(r.cacheDir, name)

	if _, err := os.Stat(path); err == nil {
		return path, nil // cache hit
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("downloading thumbnail: %w", err)
	}
	defer resp.Body.Close()

	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if _, err := io.Copy(f, resp.Body); err != nil {
		return "", err
	}
	return path, nil
}

func (r *Renderer) renderChafa(path string, widthCols, heightRows int) (string, error) {
	// chafa renders images as Unicode/ANSI art in terminal
	cmd := exec.Command("chafa",
		fmt.Sprintf("--size=%dx%d", widthCols, heightRows),
		"--format=symbols",
		"--colors=full",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("chafa: %w", err)
	}
	return string(out), nil
}

func (r *Renderer) renderKitty(path string, widthCols, heightRows int) (string, error) {
	// Use kitty's icat for inline image display
	// This only works inside a kitty terminal
	cmd := exec.Command("kitty", "+kitten", "icat",
		"--silent",
		"--stdin=no",
		fmt.Sprintf("--place=%dx%d@0x0", widthCols, heightRows),
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		// Fallback to chafa if kitty icat fails
		return r.renderChafa(path, widthCols, heightRows)
	}
	return string(out), nil
}

func sanitizeURL(url string) string {
	// Simple replacement to make URL safe as filename
	r := strings.NewReplacer(
		"https://", "",
		"http://", "",
		"/", "_",
		"?", "_",
		"&", "_",
		"=", "_",
		":", "_",
	)
	s := r.Replace(url)
	if len(s) > 100 {
		s = s[len(s)-100:]
	}
	return s
}
