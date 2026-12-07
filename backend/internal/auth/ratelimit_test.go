package auth

import (
	"testing"
	"time"
)

func TestSweepVergisstSchluessel(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	l := &Limiter{Max: 1, Window: time.Minute, Now: clock}
	b := &Backoff{Now: clock}
	l.Allow("192.0.2.1")
	b.Fail("192.0.2.1")

	l.Sweep()
	b.Sweep()
	if l.Len() != 1 || b.Len() != 1 {
		t.Fatal("frische Einträge müssen bleiben")
	}
	now = now.Add(time.Minute)
	l.Sweep()
	if l.Len() != 0 {
		t.Fatal("abgelaufenes Rate-Limit blieb gespeichert")
	}
	now = now.Add(BackoffMemory)
	b.Sweep()
	if b.Len() != 0 {
		t.Fatal("alter Fehlversuch blieb gespeichert")
	}
}
