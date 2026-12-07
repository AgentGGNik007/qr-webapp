package auth

import (
	"sync"
	"time"
)

// Limiter begrenzt Ereignisse je Schlüssel in einem festen Zeitfenster.
// Schlüssel (auch IP-Adressen) liegen nur im Arbeitsspeicher und werden nie geloggt.
type Limiter struct {
	Max    int
	Window time.Duration
	Now    func() time.Time

	mu      sync.Mutex
	entries map[string]*window
}

type window struct {
	start time.Time
	count int
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.Now()
	if l.entries == nil {
		l.entries = map[string]*window{}
	}
	if len(l.entries) > 10000 {
		for k, w := range l.entries {
			if now.Sub(w.start) >= l.Window {
				delete(l.entries, k)
			}
		}
	}
	w := l.entries[key]
	if w == nil || now.Sub(w.start) >= l.Window {
		w = &window{start: now}
		l.entries[key] = w
	}
	w.count++
	return w.count <= l.Max
}

// Sweep entfernt abgelaufene Einträge, damit IP-Adressen nicht im Speicher bleiben.
func (l *Limiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.Now()
	for k, w := range l.entries {
		if now.Sub(w.start) >= l.Window {
			delete(l.entries, k)
		}
	}
}

// BackoffMemory ist die Zeit ohne weiteren Fehlversuch, nach der ein Eintrag verfällt.
const BackoffMemory = 23 * time.Hour

// Backoff verzögert nach Fehlversuchen: ab dem 5. Fehler 30 s, jeweils verdoppelt bis 15 min.
type Backoff struct {
	Now func() time.Time

	mu      sync.Mutex
	entries map[string]*failures
}

type failures struct {
	count       int
	last, until time.Time
}

// Sweep entfernt Einträge ohne Fehlversuch seit BackoffMemory.
func (b *Backoff) Sweep() {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.Now()
	for k, f := range b.entries {
		if now.Sub(f.last) >= BackoffMemory {
			delete(b.entries, k)
		}
	}
}

// Len liefert die Zahl gemerkter Schlüssel.
func (b *Backoff) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.entries)
}

// Len liefert die Zahl gemerkter Schlüssel.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// Wait liefert die verbleibende Sperrzeit.
func (b *Backoff) Wait(key string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if f := b.entries[key]; f != nil {
		if d := f.until.Sub(b.Now()); d > 0 {
			return d
		}
	}
	return 0
}

func (b *Backoff) Fail(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = map[string]*failures{}
	}
	if len(b.entries) > 10000 {
		b.entries = map[string]*failures{}
	}
	f := b.entries[key]
	if f == nil {
		f = &failures{}
		b.entries[key] = f
	}
	f.count++
	f.last = b.Now()
	if f.count >= 5 {
		d := 30 * time.Second << min(f.count-5, 10)
		f.until = b.Now().Add(min(d, 15*time.Minute))
	}
}

func (b *Backoff) Reset(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.entries, key)
}
