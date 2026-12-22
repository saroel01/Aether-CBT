package main

import (
	"encoding/base64"
	"fmt"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	// qrQuietZone is the empty margin, in modules, that scanners need around the code.
	qrQuietZone = 4
	// qrEyeSize is the width, in modules, of the three corner markers.
	qrEyeSize = 7
	// qrInk is dark enough on white for any phone camera, in both themes.
	qrInk = "#16244A"
)

// qrDataURL draws text as a QR code in SVG, so it stays sharp at every size and screen scale.
func qrDataURL(text string) (string, error) {
	code, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return "", fmt.Errorf("encode qr code: %w", err)
	}
	code.DisableBorder = true
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(qrSVG(code.Bitmap()))), nil
}

func qrSVG(modules [][]bool) string {
	size := len(modules)
	isEye := func(x, y int) bool {
		return (x < qrEyeSize && y < qrEyeSize) ||
			(x >= size-qrEyeSize && y < qrEyeSize) ||
			(x < qrEyeSize && y >= size-qrEyeSize)
	}
	dark := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < size && y < size && modules[y][x] && !isEye(x, y)
	}

	var path strings.Builder
	for y := range size {
		for x := range size {
			if !dark(x, y) {
				continue
			}
			up, right, down, left := dark(x, y-1), dark(x+1, y), dark(x, y+1), dark(x-1, y)
			writeRoundedRect(&path, float64(x), float64(y), 1, [4]float64{
				qrCorner(up || left), qrCorner(up || right), qrCorner(down || right), qrCorner(down || left),
			})
		}
	}
	far := float64(size - qrEyeSize)
	for _, eye := range [][2]float64{{0, 0}, {far, 0}, {0, far}} {
		writeRoundedRect(&path, eye[0], eye[1], 7, [4]float64{2, 2, 2, 2})
		writeRoundedRect(&path, eye[0]+1, eye[1]+1, 5, [4]float64{1.2, 1.2, 1.2, 1.2})
		writeRoundedRect(&path, eye[0]+2, eye[1]+2, 3, [4]float64{0.9, 0.9, 0.9, 0.9})
	}

	full := size + 2*qrQuietZone
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="%d %d %d %d"><path fill="#fff" d="M%d %dh%dv%dh-%dz"/><path fill="%s" fill-rule="evenodd" d="%s"/></svg>`,
		-qrQuietZone, -qrQuietZone, full, full, -qrQuietZone, -qrQuietZone, full, full, full, qrInk, path.String())
}

// qrCorner rounds a corner only where no neighbouring module joins it.
func qrCorner(joined bool) float64 {
	if joined {
		return 0
	}
	return 0.42
}

// writeRoundedRect appends a square whose corner radii run clockwise from the top left.
func writeRoundedRect(path *strings.Builder, x, y, side float64, r [4]float64) {
	fmt.Fprintf(path, "M%g %gH%g", x+r[0], y, x+side-r[1])
	arc := func(radius, toX, toY float64) {
		if radius > 0 {
			fmt.Fprintf(path, "A%g %g 0 0 1 %g %g", radius, radius, toX, toY)
		}
	}
	arc(r[1], x+side, y+r[1])
	fmt.Fprintf(path, "V%g", y+side-r[2])
	arc(r[2], x+side-r[2], y+side)
	fmt.Fprintf(path, "H%g", x+r[3])
	arc(r[3], x, y+side-r[3])
	fmt.Fprintf(path, "V%g", y+r[0])
	arc(r[0], x+r[0], y)
	path.WriteByte('Z')
}
