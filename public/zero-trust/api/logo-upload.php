<?php
declare(strict_types=1);

header('Content-Type: application/json');

if ($_SERVER['REQUEST_METHOD'] !== 'POST') {
    http_response_code(405);
    echo json_encode(['error' => 'Method not allowed']);
    exit;
}

if (empty($_FILES['logo'])) {
    http_response_code(400);
    echo json_encode(['error' => 'Keine Datei übermittelt']);
    exit;
}

$file     = $_FILES['logo'];
$allowed  = ['image/png', 'image/svg+xml'];
$maxSize  = 2 * 1024 * 1024; // 2MB

if ($file['error'] !== UPLOAD_ERR_OK) {
    http_response_code(400);
    echo json_encode(['error' => 'Upload fehlgeschlagen']);
    exit;
}

$finfo = finfo_open(FILEINFO_MIME_TYPE);
$mime  = finfo_file($finfo, $file['tmp_name']);
finfo_close($finfo);

// libmagic erkennt SVGs mit führendem Kommentar nur als Text/XML
if (!in_array($mime, $allowed, true)
    && str_ends_with(strtolower($file['name']), '.svg')
    && preg_match('#^(text/|application/xml)#', (string)$mime)
    && str_contains((string)file_get_contents($file['tmp_name'], false, null, 0, 65536), '<svg')) {
    $mime = 'image/svg+xml';
}

if (!in_array($mime, $allowed, true)) {
    http_response_code(400);
    echo json_encode(['error' => 'Nur PNG und SVG erlaubt']);
    exit;
}

if ($file['size'] > $maxSize) {
    http_response_code(400);
    echo json_encode(['error' => 'Datei darf maximal 2MB groß sein']);
    exit;
}

$tmpDir = __DIR__ . '/../../../data/uploads/';

if ($mime === 'image/svg+xml') {
    // SVG temporär speichern, dann zu PNG konvertieren
    $svgName = 'logo_' . bin2hex(random_bytes(8)) . '_' . time() . '.svg';
    $svgPath = $tmpDir . $svgName;

    if (!move_uploaded_file($file['tmp_name'], $svgPath)) {
        http_response_code(500);
        echo json_encode(['error' => 'Datei konnte nicht gespeichert werden']);
        exit;
    }

    $tmpName = 'logo_' . bin2hex(random_bytes(8)) . '_' . time() . '.png';
    $tmpPath = $tmpDir . $tmpName;

    $cmd    = 'rsvg-convert -w 500 -h 500 ' . escapeshellarg($svgPath) . ' -o ' . escapeshellarg($tmpPath) . ' 2>&1';
    $output = shell_exec($cmd);
    @unlink($svgPath);

    if (!is_file($tmpPath)) {
        http_response_code(500);
        echo json_encode(['error' => 'SVG-Konvertierung fehlgeschlagen: ' . $output]);
        exit;
    }
} else {
    $tmpName = 'logo_' . bin2hex(random_bytes(8)) . '_' . time() . '.png';
    $tmpPath = $tmpDir . $tmpName;

    if (!move_uploaded_file($file['tmp_name'], $tmpPath)) {
        http_response_code(500);
        echo json_encode(['error' => 'Datei konnte nicht gespeichert werden']);
        exit;
    }
}

echo json_encode([
    'success'   => true,
    'tmp_name'  => $tmpName,
]);
