<?php
declare(strict_types=1);
$showFooter          = $showFooter          ?? true;
$showFooterThemeMenu = $showFooterThemeMenu ?? true;
$footerLinks         = $footerLinks         ?? [];
$jsPathFs = __DIR__ . '/../public/assets/js/app.js';
$jsVer    = is_file($jsPathFs) ? (string) filemtime($jsPathFs) : (string) time();

// Build-Datum und Version kommen als Build-Args aus dem Image
$buildTs    = strtotime((string) getenv('APP_BUILD_DATE'));
$buildLabel = $buildTs ? date('d.m.Y', $buildTs) : '';
$appVersion = (string) getenv('APP_VERSION');
if ($appVersion !== '') {
    $buildLabel = trim($buildLabel . ' · ' . $appVersion, ' ·');
}
?>
<?php if ($showFooter): ?>
  <footer class="app-footer">

    <div class="footer-left">
      <span class="footer-date"><?= htmlspecialchars($buildLabel, ENT_QUOTES, 'UTF-8') ?></span>
      <?php foreach ($footerLinks as $link): ?>
        <a href="<?= htmlspecialchars($link['href'], ENT_QUOTES, 'UTF-8') ?>">
          <?= htmlspecialchars($link['label'], ENT_QUOTES, 'UTF-8') ?>
        </a>
      <?php endforeach; ?>
    </div>

    <div class="footer-right">
      <?php if ($showFooterThemeMenu): ?>
        <div class="footer-theme">
          <button id="theme-menu-toggle" class="btn" type="button" aria-label="Theme auswählen">
            <span class="icon icon-dark" aria-hidden="true"></span>
            <span id="theme-label">Dark</span>
          </button>
          <div id="theme-menu" class="theme-menu">
            <button class="theme-menu-item" type="button" data-theme="light">
              <span class="icon icon-light" aria-hidden="true"></span>
              Light
            </button>
            <button class="theme-menu-item" type="button" data-theme="grey">
              <span class="icon icon-grey" aria-hidden="true"></span>
              Grey
            </button>
            <button class="theme-menu-item" type="button" data-theme="dark">
              <span class="icon icon-dark" aria-hidden="true"></span>
              Dark
            </button>
            <button class="theme-menu-item" type="button" data-theme="contrast">
              <span class="icon icon-contrast" aria-hidden="true"></span>
              High Contrast
            </button>
          </div>
        </div>
      <?php endif; ?>
    </div>

  </footer>
<?php endif; ?>
</div>
<script src="/assets/js/app.js?v=<?= htmlspecialchars($jsVer, ENT_QUOTES, 'UTF-8') ?>"></script>
</body>
</html>
