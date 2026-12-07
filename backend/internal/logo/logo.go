// Package logo prüft hochgeladene Logos und spricht den rembg-Dienst an.
package logo

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image/png"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	MaxUpload = 2 << 20
	maxSide   = 4096
	maxPixels = 12_000_000
)

// UserError ist eine Meldung, die an den Browser gehen darf.
type UserError string

func (e UserError) Error() string { return string(e) }

// Service ist der Python-Container (nur im internen Netz).
type Service struct {
	URL    string
	Client *http.Client
}

func NewService(url string) *Service {
	return &Service{URL: url, Client: &http.Client{Timeout: 150 * time.Second}}
}

func (s *Service) call(ctx context.Context, path, contentType string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	res, err := s.Client.Do(req)
	if err != nil {
		return nil, errors.New("Bilddienst nicht erreichbar")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("Bilddienst meldet HTTP " + res.Status)
	}
	out, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	return out, checkPNG(out)
}

// RemoveBackground stellt das Logo frei (u2net). Nur der Alphakanal ändert sich.
func (s *Service) RemoveBackground(ctx context.Context, data []byte) ([]byte, error) {
	return s.call(ctx, "/remove", "image/png", data)
}

// Prepare erkennt den Typ am Inhalt und liefert ein PNG.
// Gewöhnliche PNGs bleiben Byte für Byte unverändert.
func (s *Service) Prepare(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) > MaxUpload {
		return nil, UserError("Datei darf maximal 2MB groß sein")
	}
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		if err := checkPNG(data); err != nil {
			return nil, err
		}
		// Eingebettetes Farbprofil nach sRGB umrechnen, sonst verschieben sich die Farben
		if hasChunk(data, "iCCP") {
			return s.call(ctx, "/normalize", "image/png", data)
		}
		return data, nil
	}
	if err := checkSVG(data); err != nil {
		return nil, err
	}
	return s.call(ctx, "/svg2png", "image/svg+xml", data)
}

func checkPNG(data []byte) error {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return UserError("Die PNG-Datei ist beschädigt")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return UserError("Bild ist zu groß (maximal 4096 px Kantenlänge, 12 Megapixel)")
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return UserError("Die PNG-Datei ist beschädigt")
	}
	return nil
}

func hasChunk(data []byte, name string) bool {
	for p := 8; p+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[p:]))
		typ := string(data[p+4 : p+8])
		if typ == name {
			return true
		}
		if typ == "IDAT" || n < 0 || n > len(data) {
			return false
		}
		p += 12 + n
	}
	return false
}

// checkSVG lässt nur SVGs ohne DTD und ohne externe Verweise durch.
func checkSVG(data []byte) error {
	bad := UserError("Nur PNG und SVG erlaubt")
	external := UserError("SVG mit externen Verweisen oder DTD ist nicht erlaubt")
	dec := xml.NewDecoder(bytes.NewReader(data))
	root := false
	inStyle := 0
	checkCSS := func(css string) error {
		l := strings.ToLower(css)
		if strings.Contains(l, "@import") || strings.Contains(l, `\`) {
			return external
		}
		for _, part := range strings.Split(l, "url(")[1:] {
			t := strings.TrimLeft(part, " \t\r\n'\"")
			if !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "data:image/") {
				return external
			}
		}
		return nil
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return bad
		}
		switch t := tok.(type) {
		case xml.Directive:
			return external
		case xml.ProcInst:
			if t.Target != "xml" {
				return external
			}
		case xml.StartElement:
			if !root {
				if t.Name.Local != "svg" {
					return bad
				}
				root = true
			}
			if t.Name.Local == "style" {
				inStyle++
			}
			for _, a := range t.Attr {
				v := strings.TrimSpace(strings.ToLower(a.Value))
				if a.Name.Local == "href" && !strings.HasPrefix(v, "#") &&
					!strings.HasPrefix(v, "data:image/png") && !strings.HasPrefix(v, "data:image/jpeg") {
					return external
				}
				if err := checkCSS(a.Value); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if t.Name.Local == "style" {
				inStyle--
			}
		case xml.CharData:
			if inStyle > 0 {
				if err := checkCSS(string(t)); err != nil {
					return err
				}
			}
		}
	}
	if !root {
		return bad
	}
	return nil
}
