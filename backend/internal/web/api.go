package web

import (
	"context"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/app"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/discord"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/logo"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/mail"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/qr"
)

// ---- Einladungen ----------------------------------------------------------

func (s *Server) listInvitations(w http.ResponseWriter, _ *http.Request, _ auth.Session) {
	list, err := s.App.Invites.List()
	if err != nil {
		s.serverError(w, "Einladungen lesen", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"items": list, "now": s.App.Now().Unix()})
}

func (s *Server) createInvitation(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if !s.inviteRate.Allow(sess.ID) || !s.inviteRate.Allow("ip:"+s.clientKey(r)) {
		fail(w, http.StatusTooManyRequests, "Zu viele Einladungen. Bitte später erneut.")
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	email, err := auth.NormalizeEmail(in.Email)
	if err != nil {
		fail(w, http.StatusBadRequest, "Ungültige E-Mail-Adresse")
		return
	}
	id, token, err := s.App.Invites.Create(email)
	if err != nil {
		s.serverError(w, "Einladung anlegen", err)
		return
	}
	link := s.App.Cfg.AdminBaseURL + "/invite/" + token
	if err := s.App.Mail.Send(invitationMail(email, link)); err != nil {
		s.App.Log.Error("Einladungsmail nicht versendet", "recipient", mail.Redact(email), "error", err)
		fail(w, http.StatusBadGateway, "Einladung angelegt, aber die E-Mail konnte nicht versendet werden.")
		return
	}
	if err := s.App.Invites.MarkSent(id); err != nil {
		s.serverError(w, "Versand vermerken", err)
		return
	}
	s.App.Log.Info("Einladung versendet", "recipient", mail.Redact(email))
	reply(w, http.StatusCreated, map[string]bool{"success": true})
}

func invitationMail(to, link string) mail.Message {
	l := html.EscapeString(link)
	return mail.Message{
		To:      to,
		Subject: "Einladung zum Framenode QR-Dashboard",
		Text: "Hallo,\n\ndu wurdest als Administrator für das Framenode QR-Dashboard eingeladen.\n\n" +
			"Öffne den folgenden Link und melde dich mit dem Google-Konto dieser E-Mail-Adresse an:\n" + link + "\n\n" +
			"Der Link ist 3 Stunden gültig und nur einmal verwendbar.\n" +
			"Wenn du keine Einladung erwartest, kannst du diese Nachricht ignorieren.\n",
		HTML: `<!doctype html><html lang="de"><body style="font-family:system-ui,sans-serif;color:#1F2937">
<p>Hallo,</p>
<p>du wurdest als Administrator für das Framenode QR-Dashboard eingeladen.</p>
<p>Melde dich mit dem Google-Konto dieser E-Mail-Adresse an:</p>
<p><a href="` + l + `" style="background:#1D4ED8;color:#FFFFFF;padding:10px 18px;border-radius:8px;text-decoration:none">Einladung annehmen</a></p>
<p>Oder diesen Link öffnen:<br><a href="` + l + `">` + l + `</a></p>
<p>Der Link ist 3 Stunden gültig und nur einmal verwendbar.<br>
Wenn du keine Einladung erwartest, kannst du diese Nachricht ignorieren.</p>
</body></html>`,
	}
}

// ---- Discord-Invite -------------------------------------------------------

func (s *Server) getInviteURL(w http.ResponseWriter, _ *http.Request, _ auth.Session) {
	url, err := s.App.Store.Setting(app.KeyInviteURL)
	if err != nil {
		s.serverError(w, "Einstellung lesen", err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"url": url})
}

func (s *Server) checkInviteURL(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	url, ok := s.App.CheckInvite(ctx)
	reply(w, http.StatusOK, map[string]any{"url": url, "reachable": ok})
}

func (s *Server) setInviteURL(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	var in struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	url := discord.Normalize(in.URL)
	if url == "" {
		fail(w, http.StatusBadRequest, "URL darf nicht leer sein")
		return
	}
	if _, ok := discord.ParseInvite(url); !ok {
		fail(w, http.StatusBadRequest, "Ungültige Discord Invite URL")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := s.App.Discord.Check(ctx, url); err != nil {
		fail(w, http.StatusUnprocessableEntity, "URL ist nicht erreichbar oder gehört nicht zum Server")
		return
	}
	if err := s.App.Store.SetSetting(app.KeyInviteURL, url); err != nil {
		s.serverError(w, "Einstellung speichern", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"success": true, "url": url})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	q := r.URL.Query()
	mode := q.Get("mode")
	if mode != "week" {
		mode = "month"
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	data, err := s.App.Statistics(r.Context(), mode, offset)
	if err != nil {
		s.serverError(w, "Statistik", err)
		return
	}
	reply(w, http.StatusOK, data)
}

// ---- Logo -----------------------------------------------------------------

func (s *Server) logoError(w http.ResponseWriter, err error, fallback string) {
	var ue logo.UserError
	if errors.As(err, &ue) {
		fail(w, http.StatusBadRequest, ue.Error())
		return
	}
	s.App.Log.Error(fallback, "error", err)
	fail(w, http.StatusBadGateway, fallback)
}

func (s *Server) uploadLogo(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if !s.uploadRate.Allow(sess.ID) {
		fail(w, http.StatusTooManyRequests, "Zu viele Uploads. Bitte kurz warten.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, logo.MaxUpload+64<<10)
	// Direkt streamen: keine Zwischendateien, der Dateiname wird nie übernommen
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, http.StatusBadRequest, "Keine Datei übermittelt")
		return
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "logo" {
		fail(w, http.StatusBadRequest, "Keine Datei übermittelt")
		return
	}
	data, err := io.ReadAll(io.LimitReader(part, logo.MaxUpload+1))
	if err != nil || len(data) > logo.MaxUpload {
		fail(w, http.StatusBadRequest, "Datei darf maximal 2MB groß sein")
		return
	}
	png, err := s.App.Logo.Prepare(r.Context(), data)
	if err != nil {
		s.logoError(w, err, "Konvertierung fehlgeschlagen")
		return
	}
	name, err := s.App.SaveUpload(png)
	if err != nil {
		s.serverError(w, "Logo speichern", err)
		return
	}
	reply(w, http.StatusCreated, map[string]string{"name": name})
}

func (s *Server) readUpload(w http.ResponseWriter, name string) ([]byte, bool) {
	data, err := s.App.ReadUpload(name)
	if errors.Is(err, fs.ErrNotExist) {
		fail(w, http.StatusNotFound, "Logo nicht gefunden, bitte erneut hochladen")
		return nil, false
	}
	if err != nil {
		s.serverError(w, "Logo lesen", err)
		return nil, false
	}
	return data, true
}

func (s *Server) showLogo(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	if data, ok := s.readUpload(w, r.PathValue("name")); ok {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	}
}

func (s *Server) removeBackground(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if !s.uploadRate.Allow(sess.ID) {
		fail(w, http.StatusTooManyRequests, "Zu viele Anfragen. Bitte kurz warten.")
		return
	}
	name := r.PathValue("name")
	data, ok := s.readUpload(w, name)
	if !ok {
		return
	}
	out, err := s.App.Logo.RemoveBackground(r.Context(), data)
	if err != nil {
		s.logoError(w, err, "Hintergrundentfernung fehlgeschlagen")
		return
	}
	next, err := s.App.SaveUpload(out)
	if err != nil {
		s.serverError(w, "Logo speichern", err)
		return
	}
	s.App.DropUpload(name)
	reply(w, http.StatusOK, map[string]string{"name": next})
}

// ---- QR-Codes -------------------------------------------------------------

type qrRequest struct {
	FG       string   `json:"fg"`
	BG       string   `json:"bg"`
	LogoName string   `json:"logo_name"`
	LogoX    *float64 `json:"logo_x"`
	LogoY    *float64 `json:"logo_y"`
	LogoSize int      `json:"logo_size"`
}

// options liest die Anfrage. Der Inhalt des Codes kommt nie vom Browser.
func (s *Server) options(w http.ResponseWriter, r *http.Request) (qr.Options, string, bool) {
	var in qrRequest
	if !readJSON(w, r, &in) {
		return qr.Options{}, "", false
	}
	o := qr.Options{Content: s.App.Cfg.QRContent(), FG: in.FG, BG: in.BG}
	if in.LogoName != "" {
		data, ok := s.readUpload(w, in.LogoName)
		if !ok {
			return qr.Options{}, "", false
		}
		l := &qr.Logo{PNG: data, X: 0.5, Y: 0.5, Size: min(max(in.LogoSize, qr.MinLogoSize), qr.MaxLogoSize)}
		if in.LogoX != nil && in.LogoY != nil {
			l.X, l.Y = *in.LogoX, *in.LogoY
		}
		o.Logo = l
	}
	return o, in.LogoName, true
}

func (s *Server) qrError(w http.ResponseWriter, err error) {
	if errors.Is(err, qr.ErrColor) || errors.Is(err, qr.ErrZone) || errors.Is(err, qr.ErrLogo) {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.serverError(w, "QR-Code erzeugen", err)
}

func (s *Server) previewQR(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if !s.previewRate.Allow(sess.ID) {
		fail(w, http.StatusTooManyRequests, "Zu viele Anfragen. Bitte kurz warten.")
		return
	}
	o, _, ok := s.options(w, r)
	if !ok {
		return
	}
	png, _, err := qr.Render(o)
	if err != nil {
		s.qrError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"preview": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}

func (s *Server) saveQR(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	o, logoName, ok := s.options(w, r)
	if !ok {
		return
	}
	item, err := s.App.SaveQR(o)
	if err != nil {
		s.qrError(w, err)
		return
	}
	if logoName != "" {
		s.App.DropUpload(logoName)
	}
	reply(w, http.StatusCreated, item)
}

func (s *Server) library(w http.ResponseWriter, _ *http.Request, _ auth.Session) {
	items, err := s.App.Library()
	if err != nil {
		s.serverError(w, "Bibliothek lesen", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"items": items, "limit": app.LibrarySize})
}

func (s *Server) layout(w http.ResponseWriter, _ *http.Request, _ auth.Session) {
	zones, err := qr.ForbiddenZones(s.App.Cfg.QRContent())
	if err != nil {
		s.serverError(w, "QR-Layout", err)
		return
	}
	// Platzhalter für die Positionierung ist der echte Code ohne Logo
	png, _, err := qr.Render(qr.Options{Content: s.App.Cfg.QRContent(), FG: "#000000", BG: "#FFFFFF"})
	if err != nil {
		s.serverError(w, "QR-Layout", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{
		"size": qr.Size, "min_logo": qr.MinLogoSize, "max_logo": qr.MaxLogoSize, "zones": zones,
		"placeholder": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

func (s *Server) qrFile(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	stamp, ext, _ := strings.Cut(r.PathValue("file"), ".")
	path, ok := s.App.QRFile(stamp, ext)
	if !ok {
		fail(w, http.StatusNotFound, "Nicht gefunden")
		return
	}
	if ext == "svg" {
		w.Header().Set("Content-Type", "image/svg+xml")
	}
	if r.URL.Query().Has("download") {
		w.Header().Set("Content-Disposition", `attachment; filename="qr_`+stamp+"."+ext+`"`)
	}
	http.ServeFile(w, r, path)
}
