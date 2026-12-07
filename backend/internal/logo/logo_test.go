package logo

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/discord"
)

func TestPrepare(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	plain := b.Bytes()
	var called string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = r.URL.Path
		_, _ = w.Write(plain)
	}))
	defer srv.Close()
	s := NewService(srv.URL)

	got, err := s.Prepare(context.Background(), plain)
	if err != nil || !bytes.Equal(got, plain) || called != "" {
		t.Fatal("PNG muss unverändert bleiben", err, called)
	}
	// iCCP-Chunk hinter IHDR (33 Bytes) einsetzen
	icc := append(append(append([]byte{}, plain[:33]...), 0, 0, 0, 0, 'i', 'C', 'C', 'P', 0, 0, 0, 0), plain[33:]...)
	if !hasChunk(icc, "iCCP") || hasChunk(plain, "iCCP") {
		t.Fatal("Profilerkennung")
	}
	if _, err := s.Prepare(context.Background(), []byte(`<?xml version="1.0"?><!-- x --><svg xmlns="http://www.w3.org/2000/svg"><use href="#a"/><rect fill="url(#g)"/></svg>`)); err != nil || called != "/svg2png" {
		t.Fatal("SVG", err, called)
	}

	for name, in := range map[string]string{
		"JPEG":        "\xff\xd8\xff\xe0kein bild",
		"HTML":        "<html><svg/></html>",
		"Text":        "hallo",
		"kaputt":      "\x89PNG\r\n\x1a\nxxxx",
		"DTD":         `<!DOCTYPE svg [<!ENTITY a "b">]><svg/>`,
		"Datei":       `<svg><image href="/etc/passwd"/></svg>`,
		"extern":      `<svg><image xmlns:x="http://www.w3.org/1999/xlink" x:href="http://example.test/a.png"/></svg>`,
		"CSS":         `<svg><style>@import url(http://example.test/a.css);</style></svg>`,
		"CSS-Attr":    `<svg><rect style="fill:url(file:///etc/passwd)"/></svg>`,
		"SVG in data": `<svg><image href="data:image/svg+xml;base64,PHN2Zy8+"/></svg>`,
		"zu groß":     string(make([]byte, MaxUpload+1)),
	} {
		var ue UserError
		if _, err := s.Prepare(context.Background(), []byte(in)); !errors.As(err, &ue) {
			t.Errorf("%s nicht abgelehnt: %v", name, err)
		}
	}
}

func TestInviteURLAllowlist(t *testing.T) {
	for url, want := range map[string]bool{
		"https://discord.gg/abc-123": true, "https://discord.com/invite/abc": true,
		"http://discord.gg/abc": false, "https://discord.gg.evil.test/abc": false, "https://evil.test/discord.gg/abc": false,
		"https://discord.gg/abc?x=1": false, "https://discord.gg/a/../b": false, "https://discord.com/api/abc": false,
		"https://user@discord.gg/abc": false,
	} {
		if _, ok := discord.ParseInvite(url); ok != want {
			t.Errorf("%s: %v", url, ok)
		}
	}
}
