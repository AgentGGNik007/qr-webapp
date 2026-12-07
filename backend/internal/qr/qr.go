// Package qr rendert QR-Codes als PNG und SVG, optional mit Logo.
//
// Maße wie bisher: Fehlerkorrektur H, 400 px Nutzfläche plus 10 px Rand = 420 px,
// ganzzahlige Modulgröße, Rest geht in den Rand.
package qr

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/image/draw"
)

const (
	Size        = 420
	innerSize   = 400
	minVersion  = 5 // wie die bisher erzeugten Codes
	MinLogoSize = 20
	MaxLogoSize = 80
)

// Zone ist ein gesperrter Bereich in Pixeln des 420er-Bildes.
type Zone struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Logo beschreibt die Platzierung: X/Y ist die Mitte relativ zur Bildbreite.
type Logo struct {
	PNG  []byte
	X, Y float64
	Size int
}

type Options struct {
	Content string
	FG, BG  string
	Logo    *Logo
}

var (
	ErrColor = errors.New("Ungültige Farbwerte")
	ErrZone  = errors.New("Logo liegt in einer gesperrten Zone. Bitte verschieben.")
	ErrLogo  = errors.New("Logo konnte nicht gelesen werden")
	hexRe    = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

func parseColor(s string) (color.NRGBA, error) {
	if !hexRe.MatchString(s) {
		return color.NRGBA{}, ErrColor
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, ErrColor
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, nil
}

type matrix struct {
	bits          [][]bool
	block, margin int
	version       int
}

func encode(content string) (matrix, error) {
	code, err := qrcode.NewWithForcedVersion(content, minVersion, qrcode.Highest)
	if err != nil {
		// Inhalt zu lang für Version 5: kleinste passende Version wählen
		if code, err = qrcode.New(content, qrcode.Highest); err != nil {
			return matrix{}, err
		}
	}
	code.DisableBorder = true
	bits := code.Bitmap()
	block := innerSize / len(bits)
	return matrix{bits: bits, block: block, margin: (Size - block*len(bits)) / 2, version: code.VersionNumber}, nil
}

// ForbiddenZones sind die drei Finder-Muster und das Ausrichtungsmuster unten rechts.
func ForbiddenZones(content string) ([]Zone, error) {
	m, err := encode(content)
	if err != nil {
		return nil, err
	}
	zones := []Zone{{16, 16, 81, 81}, {323, 16, 81, 81}, {16, 323, 81, 81}}
	if n := len(m.bits); m.version >= 2 && m.version <= 6 {
		// Ausrichtungsmuster: 5×5 Module, Beginn 9 Module vor dem Ende
		p := m.margin + (n-9)*m.block
		zones = append(zones, Zone{p, p, 5 * m.block, 5 * m.block})
	}
	return zones, nil
}

func inZone(zones []Zone, x, y float64, size int) bool {
	half := float64(size) / 2
	cx, cy := x*Size, y*Size
	for _, z := range zones {
		if cx-half < float64(z.X+z.W) && cx+half > float64(z.X) && cy-half < float64(z.Y+z.H) && cy+half > float64(z.Y) {
			return true
		}
	}
	return false
}

// fit passt das Logo seitenverhältnistreu in das Quadrat size×size um (x,y) ein.
func fit(w, h int, x, y float64, size int) image.Rectangle {
	dw, dh := size, size
	if w > h {
		dh = max(1, int(math.Round(float64(size)*float64(h)/float64(w))))
	} else if h > w {
		dw = max(1, int(math.Round(float64(size)*float64(w)/float64(h))))
	}
	x0 := int(math.Round(x*Size - float64(dw)/2))
	y0 := int(math.Round(y*Size - float64(dh)/2))
	return image.Rect(x0, y0, x0+dw, y0+dh)
}

// Render liefert PNG und SVG mit identischem Aufbau.
func Render(o Options) (pngData, svgData []byte, err error) {
	fg, err := parseColor(o.FG)
	if err != nil {
		return nil, nil, err
	}
	bg, err := parseColor(o.BG)
	if err != nil {
		return nil, nil, err
	}
	m, err := encode(o.Content)
	if err != nil {
		return nil, nil, err
	}

	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	var path strings.Builder
	for y, row := range m.bits {
		for x, dark := range row {
			if !dark {
				continue
			}
			px, py := m.margin+x*m.block, m.margin+y*m.block
			draw.Draw(img, image.Rect(px, py, px+m.block, py+m.block), image.NewUniform(fg), image.Point{}, draw.Src)
			fmt.Fprintf(&path, "M%d %dh%dv%dh-%dz", px, py, m.block, m.block, m.block)
		}
	}

	var logoElement string
	if l := o.Logo; l != nil {
		if l.Size < MinLogoSize || l.Size > MaxLogoSize || !(l.X >= 0 && l.X <= 1 && l.Y >= 0 && l.Y <= 1) {
			return nil, nil, errors.New("Logo-Position oder -Größe außerhalb der Grenzen")
		}
		zones, err := ForbiddenZones(o.Content)
		if err != nil {
			return nil, nil, err
		}
		if inZone(zones, l.X, l.Y, l.Size) {
			return nil, nil, ErrZone
		}
		src, err := png.Decode(bytes.NewReader(l.PNG))
		if err != nil {
			return nil, nil, ErrLogo
		}
		r := fit(src.Bounds().Dx(), src.Bounds().Dy(), l.X, l.Y, l.Size)
		draw.CatmullRom.Scale(img, r, src, src.Bounds(), draw.Over, nil)
		// Das SVG bettet die unveränderten PNG-Bytes ein
		logoElement = fmt.Sprintf(`<image x="%d" y="%d" width="%d" height="%d" preserveAspectRatio="xMidYMid meet" xlink:href="data:image/png;base64,%s"/>`,
			r.Min.X, r.Min.Y, r.Dx(), r.Dy(), base64.StdEncoding.EncodeToString(l.PNG))
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, nil, err
	}
	svg := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" version="1.1" width="%[1]d" height="%[1]d" viewBox="0 0 %[1]d %[1]d">
<rect width="%[1]d" height="%[1]d" fill="%[2]s"/>
<path fill="%[3]s" shape-rendering="crispEdges" d="%[4]s"/>
%[5]s
</svg>
`, Size, strings.ToUpper(o.BG), strings.ToUpper(o.FG), path.String(), logoElement)
	return out.Bytes(), []byte(svg), nil
}
