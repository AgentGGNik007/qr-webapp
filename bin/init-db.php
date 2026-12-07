<?php
declare(strict_types=1);

if (PHP_SAPI !== 'cli') exit(1);

require_once __DIR__ . '/../includes/schema.php';

initSchema(getDB());
echo "init-db: Schema vorhanden\n";
