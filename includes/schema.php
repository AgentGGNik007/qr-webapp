<?php
declare(strict_types=1);

require_once __DIR__ . '/config.php';

/**
 * Legt fehlende Tabellen an. Bestehende Tabellen und Daten bleiben unverändert.
 */
function initSchema(PDO $db): void {
    $db->exec('CREATE TABLE IF NOT EXISTS config (
        key   TEXT PRIMARY KEY,
        value TEXT NOT NULL
    )');
    $db->exec('CREATE TABLE IF NOT EXISTS tracking_days (
        date       TEXT PRIMARY KEY,
        created_at TEXT
    )');
}
