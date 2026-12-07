package app

import (
	"context"
	"testing"
	"time"
)

func TestInviteRetention(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, Berlin)
	a := newApp(t, now)
	ago := func(days int) int64 { return now.AddDate(0, 0, -days).Unix() }
	for _, v := range []struct {
		email   string
		expires int64
		used    any
	}{
		{"abgelaufen-alt@example.test", ago(31), nil},
		{"angenommen-alt@example.test", ago(31), ago(31)},
		{"abgelaufen-neu@example.test", ago(29), nil},
		{"angenommen-neu@example.test", ago(40), ago(29)},
		{"offen@example.test", ago(-1), nil},
	} {
		if _, err := a.Store.DB.Exec(`INSERT INTO invitations (email, token_hash, created_at, expires_at, used_at) VALUES (?, ?, ?, ?, ?)`,
			v.email, v.email, ago(50), v.expires, v.used); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Store.DB.Exec(`INSERT INTO admins (email, created_at) VALUES ('angenommen-alt@example.test', ?)`, ago(31)); err != nil {
		t.Fatal(err)
	}
	a.Daily(context.Background())

	var left, admins int
	if err := a.Store.DB.QueryRow(`SELECT COUNT(*) FROM invitations WHERE email LIKE '%-alt@%'`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("alte Einladungen: %d %v", left, err)
	}
	if err := a.Store.DB.QueryRow(`SELECT COUNT(*) FROM invitations`).Scan(&left); err != nil || left != 3 {
		t.Fatalf("verbleibende Einladungen: %d %v", left, err)
	}
	if err := a.Store.DB.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&admins); err != nil || admins != 1 {
		t.Fatalf("Admin-Konto muss bleiben: %d %v", admins, err)
	}
}
