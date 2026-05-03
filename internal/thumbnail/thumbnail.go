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

	"AYT/m/internal/sixel"
)

// Protocol для отрисовки превью.
type Protocol int

const (
	ProtocolAuto  Protocol = iota
	ProtocolSixel                 // нативный Go, без внешних зависимостей
	ProtocolChafa                 // chafa symbols — надёжный fallback
)

// Renderer конвертирует URL миниатюры в терминальное представление.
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
	// Терминалы с поддержкой Sixel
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

// Render скачивает миниатюру и возвращает строку для View().
// Вызывается только из фоновой горутины (tea.Cmd), НЕ из View() напрямую.
func (r *Renderer) Render(thumbnailURL string, widthCols, heightRows int) (string, error) {
	if thumbnailURL == "" {
		return "", nil
	}
	localPath, err := r.download(thumbnailURL)
	if err != nil {
		return "", err
	}
	switch r.protocol {
	case ProtocolSixel:
		out, err := r.renderSixel(localPath, widthCols, heightRows)
		if err == nil {
			return out, nil
		}
		// fallback: chafa
		return r.renderChafa(localPath, widthCols, heightRows)
	default:
		return r.renderChafa(localPath, widthCols, heightRows)
	}
}

// renderSixel — нативный Go, никакого exec.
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

	// ~8px на колонку, ~16px на строку
	pxW := widthCols * 8
	pxH := heightRows * 16
	scaled := scaleImage(src, pxW, pxH)
	palImg := toPaletted(scaled, 256)

	var buf bytes.Buffer
	if err := sixel.WriteImage(&buf, palImg); err != nil {
		return "", fmt.Errorf("sixel encode: %w", err)
	}
	return buf.String(), nil
}

// renderChafa — внешний процесс, только из фоновой горутины.
func (r *Renderer) renderChafa(path string, widthCols, heightRows int) (string, error) {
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

func (r *Renderer) download(url string) (string, error) {
	if err := os.MkdirAll(r.cacheDir, 0o755); err != nil {
		return "", err
	}
	name := sanitizeURL(url) + ".jpg"
	path := filepath.Join(r.cacheDir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return path, err
}

// scaleImage — билинейный ресайз без x/image, только stdlib math.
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
	r, g, bl, a := src.At(x, y).RGBA()
	return [4]uint8{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), uint8(a >> 8)}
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

// toPaletted конвертирует image.Image в *image.Paletted через Floyd-Steinberg дизеринг.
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
