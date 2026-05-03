// Package sixel encodes paletted images into DECSIXEL terminal format.
// Forked from github.com/BourgeoisBear/rasterm (MIT/ISC) — only SixelWriteImage,
// no x/term dependency.
package sixel

import (
	"fmt"
	"image"
	"io"
	"strconv"
)

const (
	sixelMin byte = 0x3f
	sixelMax byte = 0x7e
)

// WriteImage encodes a paletted image into DECSIXEL format and writes it to out.
// Since SIXEL does not support alpha, any alpha > 0 is treated as fully opaque.
// Palette entries beyond index 255 are ignored.
func WriteImage(out io.Writer, pI *image.Paletted) error {
	width, height := pI.Bounds().Dx(), pI.Bounds().Dy()
	if width <= 0 || height <= 0 || len(pI.Palette) == 0 {
		return nil
	}

	var writeErr error
	fnWri := func(v []byte) error {
		_, writeErr = out.Write(v)
		return writeErr
	}

	// DCS introducer + raster attributes
	_, writeErr = fmt.Fprintf(out, "\x1bP0;1q\"1;1;%d;%d", width, height)
	if writeErr != nil {
		return writeErr
	}

	// Whole-percentage helper
	pct := func(v uint32) uint8 { return uint8(((v + 1) * 100) >> 16) }

	// Send palette
	for ix, v := range pI.Palette {
		if ix > 255 {
			break
		}
		r, g, b, a := v.RGBA()
		if a == 0 {
			continue
		}
		_, writeErr = fmt.Fprintf(out, "#%d;2;%d;%d;%d", ix, pct(r), pct(g), pct(b))
		if writeErr != nil {
			return writeErr
		}
	}

	nColors := len(pI.Palette)
	colorUsed := make([]bool, nColors)
	blankUsed := make([]bool, nColors)
	buf := make([]byte, width*nColors)
	blankBuf := make([]byte, width*nColors)

	sixelRows := (height + 5) / 6
	for srow := 0; srow < sixelRows; srow++ {
		if srow > 0 {
			if fnWri([]byte(`-`)) != nil {
				return writeErr
			}
		}
		copy(colorUsed, blankUsed)
		copy(buf, blankBuf)

		for p := 0; p < 6; p++ {
			y := srow*6 + p
			if y >= height {
				break
			}
			for x := 0; x < width; x++ {
				ci := pI.ColorIndexAt(x, y)
				_, _, _, a := pI.Palette[ci].RGBA()
				if a == 0 {
					continue
				}
				colorUsed[ci] = true
				buf[width*int(ci)+x] |= 1 << uint(p)
			}
		}

		firstColor := false
		for n := 0; n < nColors; n++ {
			if !colorUsed[n] {
				continue
			}
			if firstColor {
				if fnWri([]byte(`$`)) != nil {
					return writeErr
				}
			}
			ci := make([]byte, 1, 4)
			ci[0] = '#'
			ci = strconv.AppendInt(ci, int64(n), 10)
			if fnWri(ci) != nil {
				return writeErr
			}

			rleCt := 0
			var prev byte = 255
			for x := 0; x < width; x++ {
				next := buf[n*width+x]
				if prev != 255 && next != prev {
					if fnWri(encodeGRI(rleCt, prev)) != nil {
						return writeErr
					}
					rleCt = 0
				}
				prev = next
				rleCt++
			}
			if fnWri(encodeGRI(rleCt, prev)) != nil {
				return writeErr
			}
			firstColor = true
		}
	}

	fnWri([]byte("\x1b\\"))
	return writeErr
}

func encodeGRI(rleCt int, sixl byte) []byte {
	if rleCt <= 0 {
		return nil
	}
	sixl = sixelMin + (sixl & 0b111111)
	tmp := make([]byte, 0, 6)
	if rleCt > 3 {
		tmp = append(tmp, '!')
		tmp = strconv.AppendInt(tmp, int64(rleCt), 10)
		tmp = append(tmp, sixl)
	} else {
		for i := 0; i < rleCt; i++ {
			tmp = append(tmp, sixl)
		}
	}
	return tmp
}
