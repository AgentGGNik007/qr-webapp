package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	RoleFirstAdmin = "first_admin"
	RoleAdmin      = "admin"

	IdleTTL     = 24 * time.Hour     // gleitend
	MaxLifetime = 7 * 24 * time.Hour // absolut ab Anmeldung
)

var ErrNoSession = errors.New("keine gültige Sitzung")

// Session ist eine geprüfte Anmeldung.
type Session struct {
	ID       string
	Role     string
	AdminID  int64
	Email    string
	AuthTime time.Time
	Expires  time.Time
}

type claims struct {
	Role     string `json:"role"`
	AuthTime int64  `json:"auth_time"`
	jwt.RegisteredClaims
}

type Sessions struct {
	DB     *sql.DB
	Secret []byte
	Now    func() time.Time
}

// RandomToken liefert 256 Bit Zufall, URL-sicher kodiert.
func RandomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken ist die gespeicherte Form eines Einladungs-Tokens.
func HashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func (s *Sessions) sign(id, role string, authTime, now time.Time) (string, time.Time, error) {
	exp := now.Add(IdleTTL)
	if limit := authTime.Add(MaxLifetime); exp.After(limit) {
		exp = limit
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Role: role, AuthTime: authTime.Unix(),
		RegisteredClaims: jwt.RegisteredClaims{
			ID: id, Audience: jwt.ClaimStrings{"session"},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(exp),
		},
	}).SignedString(s.Secret)
	return token, exp, err
}

// Create legt eine Sitzung an und liefert das JWT. adminID ist 0 für den first admin.
func (s *Sessions) Create(role string, adminID int64) (string, time.Time, error) {
	id, err := RandomToken()
	if err != nil {
		return "", time.Time{}, err
	}
	now := s.Now()
	token, exp, err := s.sign(id, role, now, now)
	if err != nil {
		return "", time.Time{}, err
	}
	var admin any
	if adminID != 0 {
		admin = adminID
	}
	_, err = s.DB.Exec(`INSERT INTO sessions (id, role, admin_id, auth_time, expires_at) VALUES (?, ?, ?, ?, ?)`,
		id, role, admin, now.Unix(), exp.Unix())
	return token, exp, err
}

// Refresh prüft das Token und stellt ein neues mit zurückgesetzter Ablaufzeit aus.
func (s *Sessions) Refresh(token string) (Session, string, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.Secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(),
		jwt.WithAudience("session"), jwt.WithTimeFunc(s.Now))
	if err != nil {
		return Session{}, "", ErrNoSession
	}
	now := s.Now()
	var sess Session
	var adminID sql.NullInt64
	var email sql.NullString
	var authTime int64
	err = s.DB.QueryRow(`SELECT s.role, s.admin_id, a.email, s.auth_time FROM sessions s
		LEFT JOIN admins a ON a.id = s.admin_id WHERE s.id = ?`, c.ID).Scan(&sess.Role, &adminID, &email, &authTime)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, "", ErrNoSession
	}
	if err != nil {
		return Session{}, "", err
	}
	sess.ID, sess.AdminID, sess.Email, sess.AuthTime = c.ID, adminID.Int64, email.String, time.Unix(authTime, 0)
	if !now.Before(sess.AuthTime.Add(MaxLifetime)) || (sess.Role == RoleAdmin && !email.Valid) {
		return Session{}, "", ErrNoSession
	}
	fresh, exp, err := s.sign(sess.ID, sess.Role, sess.AuthTime, now)
	if err != nil {
		return Session{}, "", err
	}
	sess.Expires = exp
	if _, err := s.DB.Exec(`UPDATE sessions SET expires_at = ? WHERE id = ?`, exp.Unix(), sess.ID); err != nil {
		return Session{}, "", err
	}
	return sess, fresh, nil
}

// Revoke macht die Sitzung serverseitig ungültig.
func (s *Sessions) Revoke(id string) error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE id = ?`, id)
	return err
}

// Cleanup entfernt abgelaufene Sitzungen.
func (s *Sessions) Cleanup() error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE expires_at < ?`, s.Now().Unix())
	return err
}
