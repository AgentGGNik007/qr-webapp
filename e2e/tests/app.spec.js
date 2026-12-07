// Ende-zu-Ende gegen den vollständigen Stack (siehe e2e/run.sh).
import { expect, test } from '@playwright/test';
import jsQR from 'jsqr';
import { deflateSync } from 'node:zlib';
import { PNG } from 'pngjs';
import { readFileSync, writeFileSync } from 'node:fs';

const PUBLIC = 'https://qr.framenode.net';
const ADMIN = 'https://admin.framenode.net';
const SHORT = 'https://shlink.qr.framenode.net/j';
const MOCK = 'http://mock:9000';
const MAILPIT = 'http://mailpit:8025';
const FALLBACK = 'https://disboard.org/de/server/join/1364171332778070018';
const SHOTS = '/out/screenshots';

test.describe.configure({ mode: 'serial' });

const control = (request, params) => request.get(`${MOCK}/control?` + new URLSearchParams(params));

function decode(buffer) {
  const png = PNG.sync.read(buffer);
  return jsQR(new Uint8ClampedArray(png.data), png.width, png.height)?.data;
}

// Nicht quadratisches Logo (3:1): roter Block auf weißem Grund
function logoFile(name) {
  const png = new PNG({ width: 300, height: 100 });
  for (let y = 0; y < 100; y++) {
    for (let x = 0; x < 300; x++) {
      const inner = x >= 40 && x < 260 && y >= 15 && y < 85;
      png.data.set(inner ? [220, 38, 38, 255] : [255, 255, 255, 255], (y * 300 + x) * 4);
    }
  }
  return { name, mimeType: 'image/png', buffer: PNG.sync.write(png) };
}

async function mails(request) {
  const list = await (await request.get(`${MAILPIT}/api/v1/messages`)).json();
  return Promise.all(list.messages.map(async (m) => (await request.get(`${MAILPIT}/api/v1/message/${m.ID}`)).json()));
}

// Header und Footer sind auf jeder Seite vorhanden, genau einmal, ohne waagerechtes Scrollen
async function checkLayout(page, name) {
  await expect(page.locator('header.app-header')).toHaveCount(1);
  await expect(page.locator('footer.app-footer')).toHaveCount(1);
  await expect(page.locator('footer .footer-theme')).toBeVisible();
  await expect(page.locator('footer .footer-date')).toContainText('·');
  await page.waitForLoadState('networkidle');
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow, `${name} @${width}`).toBeLessThanOrEqual(0);
    await page.screenshot({ path: `${SHOTS}/${name}-${width}.png`, fullPage: true });
  }
  await page.setViewportSize({ width: 1280, height: 900 });
}

let context; // angemeldeter Admin
let cspViolations = [];

function watch(page) {
  page.on('console', (m) => { if (/Content Security Policy/i.test(m.text())) cspViolations.push(m.text()); });
  page.on('pageerror', (e) => cspViolations.push('pageerror: ' + e.message));
}

test('Öffentliche Seiten, Layout und Hinweisseite', async ({ page, context: ctx, request }) => {
  watch(page);
  await page.goto(`${PUBLIC}/datenschutz/`);
  await expect(page.getByRole('heading', { name: 'Datenschutzerklärung' })).toBeVisible();
  await expect(page.locator('.privacy-content')).toContainText('Mailcow');
  await expect(page.locator('.privacy-content')).not.toContainText(/Cloudflare|Brevo|Zero.Trust/);
  await expect(page.locator('footer')).not.toContainText('Dashboard');
  await checkLayout(page, 'public-datenschutz');

  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: PUBLIC });
  await page.goto(`${PUBLIC}/hinweis/`);
  await expect(page.getByText('QR-Code funktioniert aktuell nicht')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Link öffnen' })).toHaveAttribute('href', FALLBACK);
  await page.getByRole('button', { name: 'Link kopieren' }).click();
  await expect(page.getByRole('status')).toHaveText('Link kopiert');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(FALLBACK);
  expect(page.url()).toBe(`${PUBLIC}/hinweis/`);
  await checkLayout(page, 'public-hinweis');

  // Theme-Wechsel bleibt erhalten
  await page.locator('#theme-menu-toggle').click();
  await page.getByRole('button', { name: 'High Contrast' }).click();
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'contrast');

  // Noch kein Invite gesetzt: /join/ führt zur Hinweisseite
  const join = await request.get(`${PUBLIC}/join/`, { maxRedirects: 0 });
  expect(join.status()).toBe(302);
  expect(join.headers().location).toBe(`${PUBLIC}/hinweis/`);
});

test('Admin-Seiten sind geschützt', async ({ page, request }) => {
  await page.goto(`${ADMIN}/dashboard/`);
  await page.waitForURL(`${ADMIN}/login/`);
  await checkLayout(page, 'admin-login');
  expect((await request.get(`${ADMIN}/api/qr`)).status()).toBe(401);
  expect((await request.get(`${PUBLIC}/api/qr`)).status()).toBe(404);
});

test('First admin lädt ein, Einladung führt per Google ins Dashboard', async ({ browser, page, request }) => {
  watch(page);
  await page.goto(`${ADMIN}/login/`);
  await page.getByText('Erstanmeldung').click();
  await page.getByLabel('Benutzername').fill('bootstrap');
  await page.getByLabel('Passwort').fill('falsches-passwort');
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('alert')).toHaveText('Anmeldung fehlgeschlagen');
  await page.getByLabel('Passwort').fill(process.env.FIRST_ADMIN_PASSWORD);
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await page.waitForURL(`${ADMIN}/einladungen/`);

  // Nur Einladungen: Dashboard leitet zurück, API verweigert
  await page.goto(`${ADMIN}/dashboard/`);
  await page.waitForURL(`${ADMIN}/einladungen/`);
  expect((await page.request.get(`${ADMIN}/api/stats`)).status()).toBe(403);

  await page.getByLabel('E-Mail-Adresse').fill('admin@example.test');
  await page.getByRole('button', { name: 'Einladen' }).click();
  await expect(page.getByRole('status')).toHaveText('Einladung versendet');
  await expect(page.getByRole('cell', { name: 'bestätigt', exact: true })).toBeVisible();
  await checkLayout(page, 'first-admin-einladungen');

  const [mail] = await mails(request);
  expect(mail.To[0].Address).toBe('admin@example.test');
  expect(mail.HTML).toContain('Einladung annehmen');
  const link = mail.Text.match(/https:\/\/admin\.framenode\.net\/invite\/[A-Za-z0-9_-]+/)[0];

  // Falsches Google-Konto
  const wrong = await browser.newContext({ ignoreHTTPSErrors: true });
  const wrongPage = await wrong.newPage();
  await control(request, { email: 'fremd@example.test' });
  await wrongPage.goto(link);
  await wrongPage.waitForURL(`${ADMIN}/login/?fehler=abgelehnt`);
  await expect(wrongPage.getByRole('alert')).toContainText('nicht möglich');
  await wrong.close();

  context = await browser.newContext({ ignoreHTTPSErrors: true, locale: 'de-DE', acceptDownloads: true, viewport: { width: 1280, height: 900 } });
  const admin = await context.newPage();
  await control(request, { email: 'admin@example.test' });
  await admin.goto(link);
  await admin.waitForURL(`${ADMIN}/dashboard/`);
  const cookie = (await context.cookies(ADMIN)).find((c) => c.name === '__Host-session');
  expect(cookie).toMatchObject({ httpOnly: true, secure: true, sameSite: 'Lax', path: '/' });

  // Einmalig
  const again = await browser.newContext({ ignoreHTTPSErrors: true });
  const againPage = await again.newPage();
  await againPage.goto(link);
  await againPage.waitForURL(`${ADMIN}/login/?fehler=einladung`);
  await again.close();
});

test('Invite-URL speichern, /join/, Kurzlink und unbekannte Codes', async ({ request }) => {
  const page = await context.newPage();
  watch(page);
  await page.goto(`${ADMIN}/dashboard/`);
  const input = page.getByLabel('Discord Invite URL');
  const save = page.getByRole('button', { name: 'Speichern' });
  await input.fill('https://example.test/abc');
  await save.click();
  await expect(page.getByText('Ungültige Discord Invite URL')).toBeVisible();
  await input.fill('https://discord.gg/fremd');
  await save.click();
  await expect(page.getByText('nicht erreichbar oder gehört nicht')).toBeVisible();
  await input.fill('https://discord.gg/gueltig');
  await save.click();
  await expect(page.getByText('URL gespeichert')).toBeVisible();
  await expect(page.getByText('Gültig', { exact: true })).toBeVisible();

  const short = await request.get(SHORT, { maxRedirects: 0 });
  expect(short.status()).toBe(302);
  expect(short.headers().location).toBe(`${PUBLIC}/join/`);
  const join = await request.get(`${PUBLIC}/join/`, { maxRedirects: 0 });
  expect(join.status()).toBe(302);
  expect(join.headers().location).toBe('https://discord.gg/gueltig');
  expect(join.headers()['cache-control']).toBe('no-store');

  for (const path of ['/jXYZ', '/gibtsnicht', '/a/b', '/']) {
    const res = await request.get('https://shlink.qr.framenode.net' + path, { maxRedirects: 0 });
    expect(res.status(), path).toBe(302);
    expect(res.headers().location, path).toBe(`${PUBLIC}/hinweis/`);
  }
  await page.close();
});

async function wizard(page, { bg, fg, logo, rembg }) {
  await page.getByRole('button', { name: /Neu generieren|QR-Code generieren/ }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('textbox', { name: 'Hintergrundfarbe', exact: true }).fill(bg);
  await dialog.getByRole('button', { name: 'Weiter' }).click();
  await dialog.getByRole('textbox', { name: 'Vordergrundfarbe', exact: true }).fill(fg);
  await dialog.getByRole('button', { name: 'Weiter' }).click();
  if (logo) {
    await dialog.getByRole('button', { name: 'Ja' }).click();
    await dialog.getByLabel('Logo-Datei').setInputFiles(logo);
    await dialog.getByRole('button', { name: 'Vorschau' }).click();
    await dialog.getByRole('button', { name: rembg ? 'Hintergrund entfernen' : 'Überspringen' }).click();
    const canvas = dialog.getByLabel('Logo-Position');
    await expect(canvas).toBeVisible({ timeout: 150_000 });
    await dialog.getByLabel('Logo-Größe').fill('80');
    // In eine gesperrte Zone ziehen: Weiter wird abgelehnt
    const drag = async (x, y) => {
      const box = await canvas.boundingBox(); // Meldungen verschieben das Feld
      await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
      await page.mouse.down();
      await page.mouse.move(box.x + box.width * x, box.y + box.height * y);
      await page.mouse.up();
    };
    await drag(0.12, 0.12);
    await dialog.getByRole('button', { name: 'Weiter' }).click();
    await expect(dialog.getByRole('alert')).toContainText('gesperrten Zone');
    await drag(0.5, 0.5);
    await expect(dialog.getByRole('alert')).toBeHidden();
    await drag(0.5, 0.5);
    await page.screenshot({ path: `${SHOTS}/wizard-position-${rembg ? 'rembg' : 'original'}.png` });
    await dialog.getByRole('button', { name: 'Weiter' }).click();
  } else {
    await dialog.getByRole('button', { name: 'Vorschau' }).click();
  }
  await expect(dialog.getByAltText('QR Vorschau')).toBeVisible();
  await page.screenshot({ path: `${SHOTS}/wizard-vorschau-${logo ? (rembg ? 'rembg' : 'logo') : 'ohne'}.png` });
  await dialog.getByRole('button', { name: 'Übernehmen' }).click();
  await expect(dialog).toBeHidden();
}

async function download(page, label) {
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('link', { name: label }).click()]);
  expect(file.suggestedFilename()).toMatch(/^qr_\d{8}_\d{6}(_\d+)?\.(png|svg)$/);
  return readFileSync(await file.path());
}

// Rendert das heruntergeladene SVG im Browser und liefert die Pixel als PNG
async function rasterize(page, svg) {
  const data = await page.evaluate(async (src) => {
    const img = new Image();
    img.src = src;
    await img.decode();
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 420;
    canvas.getContext('2d').drawImage(img, 0, 0, 420, 420);
    return canvas.toDataURL('image/png');
  }, 'data:image/svg+xml;base64,' + svg.toString('base64'));
  return Buffer.from(data.split(',')[1], 'base64');
}

const pixel = (png, x, y) => [...png.data.subarray((y * png.width + x) * 4, (y * png.width + x) * 4 + 4)];

for (const variant of [
  { name: 'ohne Logo', bg: '#FFFFFF', fg: '#000000' },
  { name: 'mit Logo', bg: '#FFF7E6', fg: '#1D3A8A', logo: logoFile('logo.png') },
  { name: 'mit Freistellung', bg: '#FFFFFF', fg: '#000000', logo: logoFile('frei.png'), rembg: true },
  {
    name: 'mit SVG-Logo', bg: '#FFFFFF', fg: '#000000',
    logo: {
      name: 'breit.svg', mimeType: 'image/svg+xml',
      buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="30" height="10"><rect width="30" height="10" fill="#dc2626"/></svg>'),
    },
  },
]) {
  test(`Wizard ${variant.name}: PNG und SVG scanbar`, async () => {
    const page = await context.newPage();
    watch(page);
    await page.goto(`${ADMIN}/dashboard/`);
    await page.waitForLoadState('networkidle');
    await wizard(page, variant);
    await page.waitForLoadState('networkidle');

    const png = await download(page, 'Download PNG');
    const svg = await download(page, 'Download SVG');
    const raster = await rasterize(page, svg);
    writeFileSync(`${SHOTS}/qr-${variant.name.replaceAll(' ', '-')}.png`, png);
    writeFileSync(`${SHOTS}/qr-${variant.name.replaceAll(' ', '-')}-aus-svg.png`, raster);
    expect(decode(png)).toBe(SHORT);
    expect(decode(raster)).toBe(SHORT);

    const image = PNG.sync.read(png);
    expect([image.width, image.height]).toEqual([420, 420]);
    if (variant.logo) {
      expect(svg.toString()).toContain('data:image/png;base64,');
      // Seitenverhältnis 3:1: 80 px breit, 27 px hoch
      expect(svg.toString()).toMatch(/width="80" height="27"/);
      for (const source of [image, PNG.sync.read(raster)]) {
        const [r, g, b] = pixel(source, 210, 210);
        expect(Math.max(Math.abs(r - 220), Math.abs(g - 38), Math.abs(b - 38)), `${r},${g},${b}`).toBeLessThanOrEqual(2);
      }
    }
    await page.close();
  });
}

test('Statistik, Bibliothek, Interessenabwägung, Einladungen', async ({ request }) => {
  // Zwei weitere Scans
  for (let i = 0; i < 2; i++) {
    await request.get(SHORT, { maxRedirects: 0, headers: { 'user-agent': 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)' } });
  }
  const page = await context.newPage();
  watch(page);
  await page.goto(`${ADMIN}/dashboard/`);
  await expect(page.getByTestId('stat-total')).not.toHaveText(/–|^0$/);
  const total = Number(await page.getByTestId('stat-total').textContent());
  await expect(page.getByTestId('stat-today')).toHaveText(String(total));
  await expect(page.getByTestId('stat-period')).toHaveText(String(total));
  await expect(page.getByRole('img', { name: 'Scans im Zeitraum' })).toBeVisible();
  await page.getByRole('button', { name: 'Woche' }).click();
  await expect(page.getByText('Diese Woche')).toBeVisible();
  await page.getByRole('button', { name: /^Zeitraum wählen/ }).click();
  await expect(page.getByRole('option').first()).toHaveText(/^KW \d+$/);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Monat' }).click();
  await page.getByRole('button', { name: 'Vergleich' }).click();
  await expect(page.getByRole('img', { name: 'Vergleich' })).toBeVisible();
  await checkLayout(page, 'admin-dashboard');

  await page.goto(`${ADMIN}/bib/`);
  await expect(page.locator('.bib-item')).toHaveCount(4);
  await expect(page.locator('.bib-badge')).toHaveCount(1);
  await checkLayout(page, 'admin-bib');

  for (const [path, name] of [['/interessensabwaegung/', 'admin-abwaegung'], ['/einladungen/', 'admin-einladungen'], ['/datenschutz/', 'admin-datenschutz']]) {
    await page.goto(ADMIN + path);
    await expect(page.getByRole('button', { name: 'Abmelden' })).toBeVisible();
    await checkLayout(page, name);
  }

  await page.getByRole('button', { name: 'Abmelden' }).click();
  await page.waitForURL(`${ADMIN}/login/`);
  expect((await page.request.get(`${ADMIN}/api/me`)).status()).toBe(401);

  // Folgeanmeldung ohne Einladung
  await control(request, { email: 'admin@example.test' });
  await page.getByRole('link', { name: 'Mit Google anmelden' }).click();
  await page.waitForURL(`${ADMIN}/dashboard/`);
});

test('Defekter Invite: Hinweisseite und genau eine Warnmail', async ({ request }) => {
  const before = (await mails(request)).length;
  await control(request, { discord: 'down' });
  for (let i = 0; i < 3; i++) {
    const res = await request.get(`${PUBLIC}/join/`, { maxRedirects: 0 });
    expect(res.headers().location).toBe(`${PUBLIC}/hinweis/`);
  }
  await expect.poll(async () => (await mails(request)).length).toBe(before + 1);
  await new Promise((r) => setTimeout(r, 1500));
  const all = await mails(request);
  expect(all.length).toBe(before + 1);
  expect(all.some((m) => m.Subject.startsWith('Warnung: Discord Invite') && m.To[0].Address === 'warnung@example.test')).toBe(true);
  await control(request, { discord: 'ok' });
});

test('Keine CSP-Verstöße und Skriptfehler', async () => {
  expect(cspViolations).toEqual([]);
});
