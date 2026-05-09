package thumbnail

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ytc/internal/sixel"
)

type Protocol int

const (
	ProtocolAuto  Protocol = iota
	ProtocolSixel           // нативный Go, без внешних процессов
	ProtocolChafa           // chafa — внешний процесс
)

type Renderer struct {
	cacheDir string
	protocol Protocol
}

func New(cacheDir string, useSixel bool) *Renderer {
	proto := ProtocolAuto
	if useSixel {
		proto = ProtocolSixel
	}
	return NewWithProtocol(cacheDir, proto)
}

func NewWithProtocol(cacheDir string, proto Protocol) *Renderer {
	if proto == ProtocolAuto {
		proto = detectProtocol()
	}
	return &Renderer{cacheDir: cacheDir, protocol: proto}
}

func detectProtocol() Protocol {
	if isSixelTerminal() {
		return ProtocolSixel
	}
	return ProtocolChafa
}

func isSixelTerminal() bool {
	sixelTerms := []string{"foot", "mlterm", "wezterm", "yaft", "contour"}
	term := strings.ToLower(os.Getenv("TERM"))
	termProgram := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	for _, t := range sixelTerms {
		if strings.Contains(term, t) || strings.Contains(termProgram, t) {
			return true
		}
	}
	return false
}

// Render скачивает миниатюру и возвращает (art, err).
// art="" + err!=nil → ошибка, показываем err.Error() в UI.
// Вызывается ТОЛЬКО из фоновой горутины (tea.Cmd).
func (r *Renderer) Render(thumbnailURL string, widthCols, heightRows int) (string, error) {
	if thumbnailURL == "" {
		return "", fmt.Errorf("no thumbnail URL")
	}

	localPath, err := r.download(thumbnailURL)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}

	switch r.protocol {
	case ProtocolSixel:
		art, err := r.renderSixel(localPath, widthCols, heightRows)
		if err == nil {
			return art, nil
		}
		// fallback → chafa
		art, err2 := r.renderChafa(localPath, widthCols, heightRows)
		if err2 == nil {
			return art, nil
		}
		return "", fmt.Errorf("sixel: %v; chafa: %v", err, err2)

	default: // ProtocolChafa
		art, err := r.renderChafa(localPath, widthCols, heightRows)
		if err != nil {
			// last resort: попробуем sixel
			art2, err2 := r.renderSixel(localPath, widthCols, heightRows)
			if err2 == nil {
				return art2, nil
			}
			return "", fmt.Errorf("chafa: %v", err)
		}
		return art, nil
	}
}

// renderSixel — нативный Go, никакого exec.Command.
func (r *Renderer) renderSixel(path string, widthCols, heightRows int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("decode: %w", err)
	}

	pxW := widthCols * 8
	pxH := heightRows * 16
	scaled := scaleImage(src, pxW, pxH)
	palImg := toPaletted(scaled, 256)

	var buf bytes.Buffer
	if err := sixel.WriteImage(&buf, palImg); err != nil {
		return "", fmt.Errorf("sixel encode: %w", err)
	}
	if buf.Len() == 0 {
		return "", fmt.Errorf("sixel: empty output")
	}
	return buf.String(), nil
}

// renderChafa — запускает chafa.
// Важно: задаём TERM=xterm-256color чтобы chafa не пытался использовать
// kitty/sixel протоколы (которые сдвигают курсор непредсказуемо в TUI).
// Используем half-block символы (▀▄) — выглядят лучше чем pure symbols,
// имеют предсказуемые размеры, и работают в любом 256-цветном терминале.
func (r *Renderer) renderChafa(path string, widthCols, heightRows int) (string, error) {
	chafaBin := findBinary("chafa")
	if chafaBin == "" {
		return "", fmt.Errorf("chafa not found in PATH")
	}

	cmd := exec.Command(chafaBin,
		fmt.Sprintf("--size=%dx%d", widthCols, heightRows),
		"--format=symbols",    // символьный режим — размеры предсказуемы для TUI
		"--symbols=half+border+ascii", // half-block (▀▄) + border chars = лучшее качество
		"--colors=full",
		"--stretch",           // точно вписываем в заданный размер
		"--no-config",
		path,
	)
	// Фиксируем окружение: не допускаем автодетекции kitty/sixel
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
	)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("chafa exit %d: %s", ee.ExitCode(), strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("chafa: %w", err)
	}
	if len(out) == 0 {
		return "", fmt.Errorf("chafa: empty output")
	}

	// Обрезаем trailing newline — иначе lipgloss добавит лишнюю пустую строку
	// при strings.Join(parts, "\n") в renderPreview.
	result := strings.TrimRight(string(out), "\n\r")

	// Гарантируем что количество строк == heightRows.
	// Если chafa вернул больше — обрезаем; меньше — нормально.
	lines := strings.Split(result, "\n")
	if len(lines) > heightRows {
		lines = lines[:heightRows]
	}
	return strings.Join(lines, "\n"), nil
}

// findBinary ищет бинарник в стандартных местах.
func findBinary(name string) string {
	// Сначала через PATH
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	// Явные пути на случай если PATH урезан
	candidates := []string{
		"/usr/bin/" + name,
		"/usr/local/bin/" + name,
		"/bin/" + name,
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (r *Renderer) download(url string) (string, error) {
	if err := os.MkdirAll(r.cacheDir, 0o755); err != nil {
		return "", err
	}
	name := sanitizeURL(url) + ".jpg"
	path := filepath.Join(r.cacheDir, name)

	// Проверяем кеш: файл должен быть непустым
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
		return path, nil
	}

	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	// YouTube отдаёт 403 без User-Agent
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; AYT/1.0)")
	req.Header.Set("Accept", "image/jpeg,image/*,*/*")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("http %d for %s", resp.StatusCode, url)
	}

	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	n, err := io.Copy(f, resp.Body)
	if err != nil {
		os.Remove(path)
		return "", fmt.Errorf("write: %w", err)
	}
	if n == 0 {
		os.Remove(path)
		return "", fmt.Errorf("empty response")
	}
	return path, nil
}

// ── Image processing ──────────────────────────────────────────────────────────

func scaleImage(src image.Image, pxW, pxH int) image.Image {
	srcB := src.Bounds()
	srcW, srcH := srcB.Dx(), srcB.Dy()
	if srcW == 0 || srcH == 0 {
		return src
	}
	scaleX := float64(pxW) / float64(srcW)
	scaleY := float64(pxH) / float64(srcH)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	dstW := int(math.Round(float64(srcW) * scale))
	dstH := int(math.Round(float64(srcH) * scale))
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	invX := float64(srcW) / float64(dstW)
	invY := float64(srcH) / float64(dstH)

	for y := 0; y < dstH; y++ {
		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*invX - 0.5
			sy := (float64(y)+0.5)*invY - 0.5
			x0 := int(math.Floor(sx))
			y0 := int(math.Floor(sy))
			fx := sx - float64(x0)
			fy := sy - float64(y0)

			c00 := rgbaAt(src, srcB, x0, y0)
			c10 := rgbaAt(src, srcB, x0+1, y0)
			c01 := rgbaAt(src, srcB, x0, y0+1)
			c11 := rgbaAt(src, srcB, x0+1, y0+1)

			dst.SetRGBA(x, y, color.RGBA{
				R: bilerp(c00[0], c10[0], c01[0], c11[0], fx, fy),
				G: bilerp(c00[1], c10[1], c01[1], c11[1], fx, fy),
				B: bilerp(c00[2], c10[2], c01[2], c11[2], fx, fy),
				A: bilerp(c00[3], c10[3], c01[3], c11[3], fx, fy),
			})
		}
	}
	return dst
}

func rgbaAt(src image.Image, b image.Rectangle, x, y int) [4]uint8 {
	if x < b.Min.X {
		x = b.Min.X
	}
	if y < b.Min.Y {
		y = b.Min.Y
	}
	if x >= b.Max.X {
		x = b.Max.X - 1
	}
	if y >= b.Max.Y {
		y = b.Max.Y - 1
	}
	rr, gg, bb, aa := src.At(x, y).RGBA()
	return [4]uint8{uint8(rr >> 8), uint8(gg >> 8), uint8(bb >> 8), uint8(aa >> 8)}
}

func bilerp(c00, c10, c01, c11 uint8, fx, fy float64) uint8 {
	top := float64(c00)*(1-fx) + float64(c10)*fx
	bot := float64(c01)*(1-fx) + float64(c11)*fx
	v := top*(1-fy) + bot*fy
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func toPaletted(src image.Image, maxColors int) *image.Paletted {
	bounds := src.Bounds()
	palette := buildPalette(src, maxColors)
	palImg := image.NewPaletted(bounds, palette)
	draw.FloydSteinberg.Draw(palImg, bounds, src, bounds.Min)
	return palImg
}

func buildPalette(src image.Image, maxColors int) color.Palette {
	type entry struct {
		c color.RGBA
		n int
	}
	bounds := src.Bounds()
	freq := make(map[color.RGBA]int)
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 4 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 4 {
			rr, gg, bb, aa := src.At(x, y).RGBA()
			c := color.RGBA{
				R: uint8(rr>>8) & 0xF8,
				G: uint8(gg>>8) & 0xF8,
				B: uint8(bb>>8) & 0xF8,
				A: uint8(aa >> 8),
			}
			freq[c]++
		}
	}
	entries := make([]entry, 0, len(freq))
	for c, n := range freq {
		entries = append(entries, entry{c, n})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].n > entries[j].n })
	palette := make(color.Palette, 0, maxColors)
	for i, e := range entries {
		if i >= maxColors {
			break
		}
		palette = append(palette, e.c)
	}
	if len(palette) == 0 {
		palette = append(palette, color.Black)
	}
	return palette
}

func sanitizeURL(url string) string {
	r := strings.NewReplacer(
		"https://", "", "http://", "",
		"/", "_", "?", "_", "&", "_", "=", "_", ":", "_",
	)
	s := r.Replace(url)
	if len(s) > 100 {
		s = s[len(s)-100:]
	}
	return s
}
