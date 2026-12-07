<?php
declare(strict_types=1);

require_once __DIR__ . '/../includes/config.php';
require_once __DIR__ . '/../includes/invite-check.php';
require_once __DIR__ . '/../includes/mailer.php';

$url = getConfig('discord_invite_url');

if (empty($url)) {
    echo "check-invite: keine URL gesetzt\n";
    exit(0);
}

if (checkInviteUrl($url)) {
    echo "check-invite: Invite-Link gültig\n";
    exit(0);
}

echo "check-invite: Invite-Link ungültig oder nicht erreichbar\n";
// Zentraler 24h-Cooldown pro URL
sendInviteErrorMail($url);
