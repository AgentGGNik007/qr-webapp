package auth

import (
	"database/sql"
	"errors"
	netmail "net/mail"
	"strings"
	"time"
)

// InviteTTL ist die Gültigkeit einer Einladung.
const InviteTTL = 3 * time.Hour

var (
	ErrInviteInvalid = errors.New("Einladung ungültig, abgelaufen oder verbraucht")
	ErrEmailMismatch = errors.New("Adresse passt nicht zur Einladung")
	ErrNotAdmin      = errors.New("kein Admin-Konto")
	ErrEmail         = errors.New("ungültige E-Mail-Adresse")
)

// NormalizeEmail prüft und vereinheitlicht eine Adresse (ohne Anzeigenamen).
func NormalizeEmail(in string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(in))
	a, err := netmail.ParseAddress(v)
	if err != nil || a.Address != v || len(v) > 254 || strings.ContainsAny(v, "\r\n \"<>,;") {
		return "", ErrEmail
	}
	return v, nil
}

type Invitation struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
	Used      bool   `json:"used"`
	Sent      bool   `json:"sent"`
}

type Invites struct {
	DB  *sql.DB
	Now func() time.Time
}

// Create legt eine Einladung an und liefert das Klartext-Token für die Mail.
func (i *Invites) Create(email string) (id int64, token string, err error) {
	if token, err = RandomToken(); err != nil {
		return 0, "", err
	}
	now := i.Now()
	res, err := i.DB.Exec(`INSERT INTO invitations (email, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		email, HashToken(token), now.Unix(), now.Add(InviteTTL).Unix())
	if err != nil {
		return 0, "", err
	}
	id, err = res.LastInsertId()
	return id, token, err
}

func (i *Invites) MarkSent(id int64) error {
	_, err := i.DB.Exec(`UPDATE invitations SET sent_at = ? WHERE id = ?`, i.Now().Unix(), id)
	return err
}

func (i *Invites) List() ([]Invitation, error) {
	rows, err := i.DB.Query(`SELECT id, email, created_at, expires_at, used_at IS NOT NULL, sent_at IS NOT NULL
		FROM invitations ORDER BY id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invitation{}
	for rows.Next() {
		var v Invitation
		if err := rows.Scan(&v.ID, &v.Email, &v.CreatedAt, &v.ExpiresAt, &v.Used, &v.Sent); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Valid prüft, ob ein Token noch einlösbar ist (ohne es zu verbrauchen).
func (i *Invites) Valid(tokenHash string) (bool, error) {
	var n int
	err := i.DB.QueryRow(`SELECT COUNT(*) FROM invitations WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		tokenHash, i.Now().Unix()).Scan(&n)
	return n == 1, err
}

// Redeem löst die Einladung ein, wenn die Adresse exakt passt, und liefert die Admin-ID.
// Bei falscher Adresse bleibt die Einladung unverbraucht.
func (i *Invites) Redeem(tokenHash, email string) (int64, error) {
	tx, err := i.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	now := i.Now().Unix()
	var invited string
	err = tx.QueryRow(`SELECT email FROM invitations WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		tokenHash, now).Scan(&invited)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrInviteInvalid
	}
	if err != nil {
		return 0, err
	}
	got, err := NormalizeEmail(email)
	if err != nil || got != invited {
		return 0, ErrEmailMismatch
	}
	if _, err := tx.Exec(`UPDATE invitations SET used_at = ? WHERE token_hash = ?`, now, tokenHash); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(`INSERT INTO admins (email, created_at, last_login_at) VALUES (?, ?, ?)
		ON CONFLICT(email) DO UPDATE SET last_login_at = excluded.last_login_at RETURNING id`, invited, now, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// Login liefert die Admin-ID zu einer bereits eingeladenen Adresse.
func (i *Invites) Login(email string) (int64, error) {
	got, err := NormalizeEmail(email)
	if err != nil {
		return 0, ErrNotAdmin
	}
	var id int64
	err = i.DB.QueryRow(`UPDATE admins SET last_login_at = ? WHERE email = ? RETURNING id`, i.Now().Unix(), got).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotAdmin
	}
	return id, err
}
