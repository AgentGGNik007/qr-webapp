// Package discord prüft Einladungslinks gegen die Discord-API.
package discord

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Nur diese Formen sind erlaubt. Abgefragt wird ausschließlich die konfigurierte API (SSRF-Schutz).
var inviteRe = regexp.MustCompile(`^https://(?:discord\.gg|discord\.com/invite)/([A-Za-z0-9-]{2,64})/?$`)

// ParseInvite liefert den Invite-Code.
func ParseInvite(u string) (string, bool) {
	m := inviteRe.FindStringSubmatch(u)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Normalize entfernt Leerraum und einen abschließenden Schrägstrich.
func Normalize(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

type Checker struct {
	APIBase string
	GuildID string
	Client  *http.Client
}

func New(apiBase, guildID string) *Checker {
	return &Checker{APIBase: apiBase, GuildID: guildID, Client: &http.Client{
		Timeout: 8 * time.Second,
		// Weiterleitungen werden nie verfolgt
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Check liefert nil, wenn der Invite existiert und zur erwarteten Guild gehört.
func (c *Checker) Check(ctx context.Context, inviteURL string) error {
	code, ok := ParseInvite(inviteURL)
	if !ok {
		return errors.New("keine gültige Discord-Invite-URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIBase+"/invites/"+code, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; FramenodeQR/2.0)")
	res, err := c.Client.Do(req)
	if err != nil {
		return errors.New("Discord nicht erreichbar")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("Discord antwortet mit HTTP " + res.Status)
	}
	var body struct {
		Guild struct {
			ID string `json:"id"`
		} `json:"guild"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return errors.New("unlesbare Antwort von Discord")
	}
	if c.GuildID == "" || body.Guild.ID != c.GuildID {
		return errors.New("Invite gehört nicht zum erwarteten Server")
	}
	return nil
}
