// Package shlink spricht die REST-API an und löscht alte Besuche in der Shlink-Datenbank.
package shlink

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	_ "modernc.org/sqlite" // SQLite-Treiber
)

type Client struct {
	URL    string
	APIKey string // wird nie geloggt
	HTTP   *http.Client
}

func New(base, key string) *Client {
	return &Client{URL: base, APIKey: key, HTTP: &http.Client{Timeout: 5 * time.Second}}
}

var ErrNotFound = errors.New("Kurzlink nicht gefunden")

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+"/rest/v3"+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("Shlink nicht erreichbar")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Shlink API: HTTP %d", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}

type ShortURL struct {
	ShortCode     string `json:"shortCode"`
	LongURL       string `json:"longUrl"`
	VisitsSummary struct {
		NonBots int `json:"nonBots"`
	} `json:"visitsSummary"`
}

func (c *Client) Get(ctx context.Context, code string) (ShortURL, error) {
	var s ShortURL
	err := c.do(ctx, http.MethodGet, "/short-urls/"+url.PathEscape(code), nil, &s)
	return s, err
}

// Create legt einen Kurzlink mit festem Slug an. Der Titel wird mitgegeben,
// damit Shlink das Ziel nicht selbst abruft.
func (c *Client) Create(ctx context.Context, slug, longURL string) error {
	return c.do(ctx, http.MethodPost, "/short-urls", map[string]any{
		"longUrl": longURL, "customSlug": slug, "title": "QR-Code", "crawlable": false,
	}, nil)
}

type visitsPage struct {
	Visits struct {
		Data []struct {
			Date time.Time `json:"date"`
		} `json:"data"`
		Pagination struct {
			PagesCount int `json:"pagesCount"`
		} `json:"pagination"`
	} `json:"visits"`
}

// Visits liefert die Zeitpunkte aller Nicht-Bot-Besuche im Zeitraum.
func (c *Client) Visits(ctx context.Context, code string, start, end time.Time) ([]time.Time, error) {
	var out []time.Time
	for page := 1; ; page++ {
		q := url.Values{
			"startDate": {start.Format(time.RFC3339)}, "endDate": {end.Format(time.RFC3339)},
			"excludeBots": {"true"}, "itemsPerPage": {"1000"}, "page": {strconv.Itoa(page)},
		}
		var p visitsPage
		if err := c.do(ctx, http.MethodGet, "/short-urls/"+url.PathEscape(code)+"/visits?"+q.Encode(), nil, &p); err != nil {
			return nil, err
		}
		for _, v := range p.Visits.Data {
			out = append(out, v.Date)
		}
		if page >= p.Visits.Pagination.PagesCount {
			return out, nil
		}
	}
}

// PruneVisits löscht Besuche vor cutoff direkt in der Shlink-Datenbank.
// Shlink hat keine eigene Aufbewahrungsfrist, und die API löscht nur alle Besuche auf einmal.
// Die Gesamtzähler (short_url_visits_counts) enthalten keine Zeitstempel und bleiben stehen.
func PruneVisits(ctx context.Context, dbPath string, cutoff time.Time) (int64, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return 0, fmt.Errorf("Shlink-Datenbank nicht lesbar: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: dbPath}).EscapedPath()+
		"?mode=rw&_pragma=busy_timeout(10000)&_pragma=secure_delete(1)")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	// Shlink speichert in UTC im Format "YYYY-MM-DD HH:MM:SS"
	res, err := db.ExecContext(ctx, `DELETE FROM visits WHERE date < ?`, cutoff.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
