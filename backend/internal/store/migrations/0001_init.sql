-- Einstellungen (Discord-Invite, Zeitpunkt der letzten Warnmail)
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Erfasste Tage, begrenzen die Navigation in der Statistik
CREATE TABLE tracking_days (
    date       TEXT PRIMARY KEY,
    created_at TEXT
);

CREATE TABLE admins (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    email         TEXT NOT NULL UNIQUE,
    created_at    INTEGER NOT NULL,
    last_login_at INTEGER
);

-- Einladungen: vom Token wird nur der SHA-256-Hash gespeichert
CREATE TABLE invitations (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    email      TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER,
    sent_at    INTEGER
);

-- Aktive Sitzungen. Fehlt der Eintrag, ist das JWT ungültig (Logout).
CREATE TABLE sessions (
    id         TEXT PRIMARY KEY,
    role       TEXT NOT NULL,
    admin_id   INTEGER REFERENCES admins(id) ON DELETE CASCADE,
    auth_time  INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);

-- Temporäre Logo-Uploads des Wizards
CREATE TABLE uploads (
    name       TEXT PRIMARY KEY,
    created_at INTEGER NOT NULL
);

-- QR-Bibliothek, Dateien liegen als <stamp>.png/.svg im Asset-Verzeichnis
CREATE TABLE qr_codes (
    stamp      TEXT PRIMARY KEY,
    content    TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

-- Verhindert doppelte Läufe geplanter Aufgaben
CREATE TABLE job_runs (
    job    TEXT NOT NULL,
    slot   TEXT NOT NULL,
    ran_at INTEGER NOT NULL,
    PRIMARY KEY (job, slot)
);
