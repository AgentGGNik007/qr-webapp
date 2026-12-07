// Package mail versendet über SMTP mit verpflichtendem STARTTLS.
package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"
)

type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string // optional
}

// Sender ist die Schnittstelle, die Tests ersetzen.
type Sender interface{ Send(Message) error }

type SMTP struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
	FromName string
	CAFile   string // zusätzliche CA, nur für Tests mit eigenem Zertifikat
}

// Redact kürzt eine Adresse für Logs.
func Redact(addr string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(addr)))
	return "mail:" + hex.EncodeToString(sum[:4])
}

func (s SMTP) Send(m Message) error {
	body, err := s.build(m)
	if err != nil {
		return err
	}
	tlsCfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if s.CAFile != "" {
		pem, err := os.ReadFile(s.CAFile)
		if err != nil {
			return err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return errors.New("SMTP_CA_FILE enthält kein Zertifikat")
		}
		tlsCfg.RootCAs = pool
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)), 10*time.Second)
	if err != nil {
		return errors.New("SMTP-Server nicht erreichbar")
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return step("Begrüßung", err)
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); !ok {
		return errors.New("SMTP-Server bietet kein STARTTLS an")
	}
	if err := c.StartTLS(tlsCfg); err != nil {
		return step("STARTTLS", err)
	}
	if err := c.Auth(smtp.PlainAuth("", s.User, s.Password, s.Host)); err != nil {
		return step("Anmeldung", err)
	}
	if err := c.Mail(s.From); err != nil {
		return step("MAIL FROM", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		return step("RCPT TO", err)
	}
	w, err := c.Data()
	if err != nil {
		return step("DATA", err)
	}
	if _, err := w.Write(body); err != nil {
		return step("DATA", err)
	}
	if err := w.Close(); err != nil {
		return step("DATA", err)
	}
	_ = c.Quit()
	return nil
}

// step gibt nur den SMTP-Statuscode weiter: Servertexte enthalten oft Adressen.
func step(name string, err error) error {
	var te *textproto.Error
	if errors.As(err, &te) {
		return fmt.Errorf("SMTP %s fehlgeschlagen (Code %d)", name, te.Code)
	}
	return fmt.Errorf("SMTP %s fehlgeschlagen (%T)", name, err)
}

func (s SMTP) build(m Message) ([]byte, error) {
	for _, v := range []string{m.To, m.Subject, s.From, s.FromName} {
		if strings.ContainsAny(v, "\r\n") {
			return nil, errors.New("Zeilenumbruch in Kopfzeile")
		}
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&buf, "%s: %s\r\n", k, v) }
	header("From", (&netmail.Address{Name: s.FromName, Address: s.From}).String())
	header("To", (&netmail.Address{Address: m.To}).String())
	header("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	header("Date", time.Now().Format(time.RFC1123Z))
	_, domain, _ := strings.Cut(s.From, "@")
	header("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	header("MIME-Version", "1.0")
	header("Auto-Submitted", "auto-generated")

	qp := func(w interface{ Write([]byte) (int, error) }, content string) error {
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(content)); err != nil {
			return err
		}
		return q.Close()
	}
	if m.HTML == "" {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		buf.WriteString("\r\n")
		return buf.Bytes(), qp(&buf, m.Text)
	}
	mp := multipart.NewWriter(&buf)
	header("Content-Type", `multipart/alternative; boundary="`+mp.Boundary()+`"`)
	buf.WriteString("\r\n")
	for _, part := range []struct{ typ, content string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		w, err := mp.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.typ + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		if err := qp(w, part.content); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), mp.Close()
}
