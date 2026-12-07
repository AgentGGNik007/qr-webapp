package qr

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	zxing "github.com/makiuchi-d/gozxing/qrcode"
)

const content = "https://shlink.qr.framenode.net/j"

func logoPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func render(t *testing.T, o Options) (image.Image, string) {
	t.Helper()
	p, s, err := Render(o)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(p))
	if err != nil {
		t.Fatal(err)
	}
	return img, string(s)
}

func decode(img image.Image) string {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return err.Error()
	}
	res, err := zxing.NewQRCodeReader().Decode(bmp, map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true})
	if err != nil {
		return err.Error()
	}
	return res.GetText()
}

func rgba(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

func TestDimensionsColorsContent(t *testing.T) {
	img, svg := render(t, Options{Content: content, FG: "#102030", BG: "#F0E0D0"})
	if img.Bounds().Dx() != 420 || img.Bounds().Dy() != 420 {
		t.Fatal(img.Bounds())
	}
	if rgba(img, 0, 0) != (color.NRGBA{0xF0, 0xE0, 0xD0, 255}) || rgba(img, 25, 25) != (color.NRGBA{0x10, 0x20, 0x30, 255}) {
		t.Fatal("Farben oder Rand weichen ab", rgba(img, 25, 25))
	}
	if got := decode(img); got != content {
		t.Fatalf("dekodiert: %q", got)
	}
	if !strings.Contains(svg, `fill="#102030"`) || !strings.Contains(svg, `width="420"`) {
		t.Fatal("SVG unvollständig")
	}
}

func TestLogoColorFidelity(t *testing.T) {
	for _, c := range []color.NRGBA{{220, 38, 38, 255}, {1, 254, 3, 255}, {127, 63, 200, 255}} {
		img, _ := render(t, Options{Content: content, FG: "#000000", BG: "#FFFFFF",
			Logo: &Logo{PNG: logoPNG(t, 200, 200, c), X: 0.5, Y: 0.5, Size: 60}})
		got := rgba(img, 210, 210)
		for _, d := range []int{int(got.R) - int(c.R), int(got.G) - int(c.G), int(got.B) - int(c.B)} {
			if d < -1 || d > 1 {
				t.Fatalf("Farbe %v wurde zu %v", c, got)
			}
		}
	}
}

func TestLogoAlpha(t *testing.T) {
	img, _ := render(t, Options{Content: content, FG: "#000000", BG: "#FFFFFF",
		Logo: &Logo{PNG: logoPNG(t, 50, 50, color.NRGBA{255, 0, 0, 0}), X: 0.5, Y: 0.5, Size: 60}})
	plain, _ := render(t, Options{Content: content, FG: "#000000", BG: "#FFFFFF"})
	for y := 180; y < 240; y++ {
		for x := 180; x < 240; x++ {
			if rgba(img, x, y) != rgba(plain, x, y) {
				t.Fatal("transparentes Logo verändert den Code")
			}
		}
	}
}

func TestNonSquareLogoKeepsAspect(t *testing.T) {
	red := color.NRGBA{255, 0, 0, 255}
	logo := logoPNG(t, 300, 100, red)
	img, svg := render(t, Options{Content: content, FG: "#000000", BG: "#FFFFFF", Logo: &Logo{PNG: logo, X: 0.5, Y: 0.5, Size: 60}})
	r := image.Rectangle{Min: image.Pt(420, 420)}
	for y := 0; y < 420; y++ {
		for x := 0; x < 420; x++ {
			if c := rgba(img, x, y); c.R > 200 && c.G < 60 && c.B < 60 {
				r.Min.X, r.Min.Y = min(r.Min.X, x), min(r.Min.Y, y)
				r.Max.X, r.Max.Y = max(r.Max.X, x+1), max(r.Max.Y, y+1)
			}
		}
	}
	if r.Dx() != 60 || r.Dy() != 20 {
		t.Fatalf("Logo ist %dx%d statt 60x20", r.Dx(), r.Dy())
	}
	if !strings.Contains(svg, `width="60" height="20"`) || !strings.Contains(svg, base64.StdEncoding.EncodeToString(logo)) {
		t.Fatal("SVG enthält das Logo nicht unverändert")
	}
}

func TestForbiddenZonesAndLimits(t *testing.T) {
	logo := logoPNG(t, 10, 10, color.NRGBA{0, 0, 0, 255})
	for _, p := range [][2]float64{{0.1, 0.1}, {0.9, 0.1}, {0.1, 0.9}, {0.786, 0.786}} {
		_, _, err := Render(Options{Content: content, FG: "#000000", BG: "#FFFFFF", Logo: &Logo{PNG: logo, X: p[0], Y: p[1], Size: 40}})
		if !errors.Is(err, ErrZone) {
			t.Fatalf("%v nicht gesperrt: %v", p, err)
		}
	}
	for _, l := range []Logo{{PNG: logo, X: 0.5, Y: 0.5, Size: 81}, {PNG: logo, X: 2, Y: 0.5, Size: 40}} {
		if _, _, err := Render(Options{Content: content, FG: "#000000", BG: "#FFFFFF", Logo: &l}); err == nil {
			t.Fatal("Grenzen nicht geprüft")
		}
	}
	if _, _, err := Render(Options{Content: content, FG: `#000000"/>`, BG: "#FFFFFF"}); !errors.Is(err, ErrColor) {
		t.Fatal("Farbe nicht geprüft")
	}
}

// Jede erlaubte Position muss auch mit dem größten, deckenden Logo lesbar bleiben.
func TestScannableAtEveryAllowedPosition(t *testing.T) {
	for name, c := range map[string]color.NRGBA{"schwarz": {0, 0, 0, 255}, "weiß": {255, 255, 255, 255}} {
		logo := logoPNG(t, 80, 80, c)
		tried, failed := 0, []string{}
		for y := 40; y <= 380; y += 10 {
			for x := 40; x <= 380; x += 10 {
				p, _, err := Render(Options{Content: content, FG: "#000000", BG: "#FFFFFF",
					Logo: &Logo{PNG: logo, X: float64(x) / 420, Y: float64(y) / 420, Size: MaxLogoSize}})
				if errors.Is(err, ErrZone) {
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				img, _ := png.Decode(bytes.NewReader(p))
				tried++
				if decode(img) != content {
					failed = append(failed, strings.Join([]string{itoa(x), itoa(y)}, "/"))
				}
			}
		}
		t.Logf("%s: %d erlaubte Positionen, %d nicht lesbar %v", name, tried, len(failed), failed)
		if tried == 0 || len(failed) > 0 {
			t.Fail()
		}
	}
}

func itoa(i int) string {
	const d = "0123456789"
	if i < 10 {
		return d[i : i+1]
	}
	return itoa(i/10) + d[i%10:i%10+1]
}
