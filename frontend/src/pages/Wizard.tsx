import { useEffect, useRef, useState, type PointerEvent } from 'react';
import { api, message, type Layout } from '../api';

type Step = 'bg' | 'fg' | 'logo' | 'rembg' | 'position' | 'preview';

const isHex = (v: string) => /^#[0-9A-Fa-f]{6}$/.test(v);
const CANVAS = 280;
const START = { x: 0.5, y: 0.5, size: 40 };

function ColorStep({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <>
      <label className="popout-label">{label}</label>
      <div className="color-row">
        <input type="color" className="color-picker" aria-label={label + ' wählen'} value={isHex(value) ? value.toLowerCase() : '#000000'}
          onChange={(e) => onChange(e.target.value.toUpperCase())} />
        <input type="text" className={'color-hex' + (isHex(value) ? '' : ' invalid')} aria-label={label} value={value} maxLength={7}
          onChange={(e) => onChange(e.target.value)} />
      </div>
    </>
  );
}

type Position = typeof START;

function inZone(layout: Layout, p: Position) {
  const half = p.size / 2;
  const cx = p.x * layout.size;
  const cy = p.y * layout.size;
  return layout.zones.some((z) => cx - half < z.x + z.w && cx + half > z.x && cy - half < z.y + z.h && cy + half > z.y);
}

function useImage(src: string) {
  const [image, setImage] = useState<HTMLImageElement | null>(null);
  useEffect(() => {
    if (!src) return;
    const img = new Image();
    img.onload = () => setImage(img);
    img.src = src;
    return () => { img.onload = null; };
  }, [src]);
  return image;
}

function Positioner({ layout, logo, position, onChange }: {
  layout: Layout; logo: string; position: Position; onChange: (p: Position) => void;
}) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const background = useImage(layout.placeholder);
  const logoImage = useImage('/api/logo/' + logo);

  useEffect(() => {
    const ctx = canvas.current!.getContext('2d')!;
    const scale = CANVAS / layout.size;
    ctx.clearRect(0, 0, CANVAS, CANVAS);
    if (background) ctx.drawImage(background, 0, 0, CANVAS, CANVAS);
    ctx.fillStyle = 'rgba(220, 38, 38, 0.35)';
    for (const z of layout.zones) ctx.fillRect(z.x * scale, z.y * scale, z.w * scale, z.h * scale);
    if (!logoImage) return;
    const box = position.size * scale;
    // Seitenverhältnis erhalten, wie beim Erzeugen
    const ratio = logoImage.naturalWidth / logoImage.naturalHeight;
    const w = ratio >= 1 ? box : box * ratio;
    const h = ratio >= 1 ? box / ratio : box;
    const cx = position.x * CANVAS;
    const cy = position.y * CANVAS;
    const blocked = inZone(layout, position);
    ctx.globalAlpha = blocked ? 0.4 : 1;
    ctx.drawImage(logoImage, cx - w / 2, cy - h / 2, w, h);
    ctx.globalAlpha = 1;
    if (blocked) {
      ctx.strokeStyle = 'rgba(220,38,38,0.9)';
      ctx.lineWidth = 2;
      ctx.strokeRect(cx - box / 2, cy - box / 2, box, box);
    }
  }, [layout, position, background, logoImage]);

  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    if (e.type === 'pointerdown') e.currentTarget.setPointerCapture(e.pointerId);
    else if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
    const r = e.currentTarget.getBoundingClientRect();
    const clamp = (v: number) => Math.max(0, Math.min(1, v));
    onChange({ ...position, x: clamp((e.clientX - r.left) / r.width), y: clamp((e.clientY - r.top) / r.height) });
  };

  return (
    <div className="logo-position-wrap">
      <div className="logo-canvas-wrap">
        <canvas ref={canvas} width={CANVAS} height={CANVAS} aria-label="Logo-Position" onPointerDown={move} onPointerMove={move} />
      </div>
      <div className="logo-size-wrap">
        <div className="logo-size-label"><span>Logo-Größe</span><span>{position.size}px</span></div>
        <input type="range" className="logo-size-slider" aria-label="Logo-Größe" min={layout.min_logo} max={layout.max_logo}
          value={position.size} onChange={(e) => onChange({ ...position, size: Number(e.target.value) })} />
      </div>
      <p className="logo-zone-hint">Rote Bereiche sind gesperrt – dort darf das Logo nicht platziert werden.</p>
    </div>
  );
}

export function Wizard({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [step, setStep] = useState<Step>('bg');
  const [bg, setBg] = useState('#FFFFFF');
  const [fg, setFg] = useState('#000000');
  const [withLogo, setWithLogo] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [logo, setLogo] = useState('');
  const [position, setPosition] = useState<Position>(START);
  const [layout, setLayout] = useState<Layout | null>(null);
  const [preview, setPreview] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');

  useEffect(() => {
    api<Layout>('/api/qr/layout').then(setLayout, (e) => setError(message(e)));
    const escape = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose(); };
    document.addEventListener('keydown', escape);
    return () => document.removeEventListener('keydown', escape);
  }, [onClose]);

  const request = (name: string) => ({
    fg, bg, logo_name: name, logo_x: position.x, logo_y: position.y, logo_size: position.size,
  });
  const go = (s: Step) => { setError(''); setStep(s); };

  const showPreview = async (name: string) => {
    go('preview');
    setPreview('');
    try {
      const data = await api<{ preview: string }>('/api/qr/preview', { json: request(name) });
      setPreview(data.preview);
    } catch (e) {
      setError(message(e));
    }
  };

  const upload = async () => {
    if (!withLogo) { setLogo(''); return showPreview(''); }
    if (!file) { setError('Bitte eine Datei wählen oder „Nein“ auswählen.'); return; }
    setBusy('upload');
    const form = new FormData();
    form.append('logo', file);
    try {
      const data = await api<{ name: string }>('/api/logo', { body: form });
      setLogo(data.name);
      setPosition(START);
      go('rembg');
    } catch (e) {
      setError(message(e));
    }
    setBusy('');
  };

  const removeBackground = async () => {
    setBusy('rembg');
    setError('');
    try {
      const data = await api<{ name: string }>(`/api/logo/${logo}/rembg`, { method: 'POST' });
      setLogo(data.name);
      setStep('position');
    } catch (e) {
      setError(message(e)); // Der Schritt bleibt offen: erneut versuchen oder überspringen
    }
    setBusy('');
  };

  const save = async () => {
    setBusy('save');
    try {
      await api('/api/qr', { json: request(logo) });
      onSaved();
    } catch (e) {
      setError(message(e));
      setBusy('');
    }
  };

  return (
    <div className="popout-backdrop" role="dialog" aria-modal="true" aria-labelledby="popout-title"
      onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="popout">
        <div className="popout-header">
          <h3 className="popout-title" id="popout-title">QR-Code generieren</h3>
          <button className="popout-close" type="button" aria-label="Schließen" onClick={onClose}>✕</button>
        </div>
        {error && <p className="status-error" role="alert">{error}</p>}

        {step === 'bg' && (
          <div className="popout-step">
            <ColorStep label="Hintergrundfarbe" value={bg} onChange={setBg} />
            <div className="popout-footer">
              <button className="btn btn-primary" type="button" disabled={!isHex(bg)} onClick={() => go('fg')}>Weiter</button>
            </div>
          </div>
        )}

        {step === 'fg' && (
          <div className="popout-step">
            <ColorStep label="Vordergrundfarbe" value={fg} onChange={setFg} />
            <div className="popout-footer">
              <button className="btn" type="button" onClick={() => go('bg')}>Zurück</button>
              <button className="btn btn-primary" type="button" disabled={!isHex(fg)} onClick={() => go('logo')}>Weiter</button>
            </div>
          </div>
        )}

        {step === 'logo' && (
          <div className="popout-step">
            <label className="popout-label">Logo einbetten?</label>
            <div className="logo-toggle">
              <button className={'btn' + (!withLogo ? ' active' : '')} type="button" onClick={() => setWithLogo(false)}>Nein</button>
              <button className={'btn' + (withLogo ? ' active' : '')} type="button" onClick={() => setWithLogo(true)}>Ja</button>
            </div>
            {withLogo && (
              <div>
                <input type="file" aria-label="Logo-Datei" accept="image/png,image/svg+xml" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
                <p className="logo-zone-hint">PNG oder SVG, maximal 2 MB</p>
              </div>
            )}
            <div className="popout-footer">
              <button className="btn" type="button" onClick={() => go('fg')}>Zurück</button>
              <button className="btn btn-primary" type="button" disabled={busy !== ''} onClick={upload}>
                {busy === 'upload' ? 'Wird hochgeladen…' : 'Vorschau'}
              </button>
            </div>
          </div>
        )}

        {step === 'rembg' && (
          <div className="popout-step">
            <label className="popout-label">Hintergrund entfernen?</label>
            <p className="logo-zone-hint">Das Logo wird mit KI analysiert und der Hintergrund automatisch entfernt. Dies kann einige Sekunden dauern.</p>
            <div className="popout-footer">
              <button className="btn" type="button" disabled={busy !== ''} onClick={() => go('position')}>Überspringen</button>
              <button className="btn btn-primary" type="button" disabled={busy !== ''} onClick={removeBackground}>
                {busy === 'rembg' ? 'Wird verarbeitet…' : 'Hintergrund entfernen'}
              </button>
            </div>
          </div>
        )}

        {step === 'position' && layout && (
          <div className="popout-step">
            <label className="popout-label">Logo positionieren</label>
            <Positioner layout={layout} logo={logo} position={position}
              onChange={(p) => { setError(''); setPosition(p); }} />
            <div className="popout-footer">
              <button className="btn" type="button" onClick={() => go('logo')}>Zurück</button>
              <button className="btn btn-primary" type="button"
                onClick={() => (inZone(layout, position)
                  ? setError('Logo liegt in einer gesperrten Zone. Bitte verschieben.')
                  : showPreview(logo))}>
                Weiter
              </button>
            </div>
          </div>
        )}

        {step === 'preview' && (
          <div className="popout-step">
            <label className="popout-label">Vorschau</label>
            <div className="popout-preview">
              {preview ? <img src={preview} alt="QR Vorschau" />
                : <div className="popout-spinner centered-state">{error ? '–' : 'Wird generiert…'}</div>}
            </div>
            <div className="popout-footer">
              <button className="btn" type="button" onClick={() => go(logo && withLogo ? 'position' : 'logo')}>Zurück</button>
              <button className="btn btn-primary" type="button" disabled={!preview || busy !== ''} onClick={save}>
                {busy === 'save' ? 'Wird gespeichert…' : 'Übernehmen'}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
