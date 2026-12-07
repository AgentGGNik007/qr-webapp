import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { api, message, type Meta, type QRItem } from '../api';
import { StatsPanel } from './StatsPanel';
import { Wizard } from './Wizard';

function QRCard({ meta }: { meta: Meta }) {
  const [latest, setLatest] = useState<QRItem | null | undefined>(undefined);
  const [wizard, setWizard] = useState(false);

  const load = useCallback(async () => {
    const data = await api<{ items: QRItem[] }>('/api/qr').catch(() => null);
    setLatest(data?.items[0] ?? null);
  }, []);
  useEffect(() => { void load(); }, [load]);

  return (
    <section className="card">
      <div className="card-header"><h2 className="card-title">QR-Code</h2></div>
      <div className="card-body">
        {latest && (
          <div className="qr-row">
            <a href="/bib/" title="Zur QR-Bibliothek">
              <img src={latest.png} alt="Aktueller QR-Code" className="qr-image qr-image-sm" />
            </a>
            <div className="btn-stack">
              <a href={latest.png + '?download'} download className="btn">Download PNG</a>
              <a href={latest.svg + '?download'} download className="btn">Download SVG</a>
              <button className="btn btn-primary" type="button" onClick={() => setWizard(true)}>Neu generieren</button>
            </div>
          </div>
        )}
        {latest === null && (
          <>
            <p className="text-muted">Noch kein QR-Code generiert.</p>
            <button className="btn btn-primary" type="button" onClick={() => setWizard(true)}>QR-Code generieren</button>
          </>
        )}
        <p className="qr-privacy-hint">
          Dieser QR-Code erfasst anonyme Scan-Statistiken. Datenschutz: {new URL(meta.public_url).host}/datenschutz
        </p>
      </div>
      {wizard && <Wizard onClose={() => setWizard(false)} onSaved={() => { setWizard(false); void load(); }} />}
    </section>
  );
}

type Check = 'unknown' | 'running' | 'ok' | 'error' | 'failed';
const checkLabels: Record<Check, string> = {
  unknown: 'Unbekannt', running: 'Wird geprüft…', ok: 'Gültig', error: 'Ungültig', failed: 'Fehler',
};
const checkColors: Record<Check, string> = {
  unknown: 'var(--text-muted)', running: 'var(--text-muted)', ok: 'var(--status-success)',
  error: 'var(--status-error)', failed: 'var(--status-error)',
};

function InviteCard() {
  const [current, setCurrent] = useState<string | null>(null);
  const [input, setInput] = useState('');
  const [status, setStatus] = useState({ kind: '', text: '' });
  const [check, setCheck] = useState<Check>('unknown');
  const [checkedAt, setCheckedAt] = useState('');

  const runCheck = useCallback(async () => {
    setCheck('running');
    try {
      const data = await api<{ reachable: boolean }>('/api/invite-url/check', { method: 'POST' });
      setCheck(data.reachable ? 'ok' : 'error');
      setCheckedAt(new Date().toLocaleString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }));
    } catch {
      setCheck('failed');
    }
  }, []);

  useEffect(() => {
    api<{ url: string }>('/api/invite-url').then((d) => setCurrent(d.url), () => undefined);
    void runCheck();
  }, [runCheck]);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setStatus({ kind: 'busy', text: 'Wird geprüft…' });
    try {
      const data = await api<{ url: string }>('/api/invite-url', { json: { url: input.trim() } });
      setCurrent(data.url);
      setInput('');
      setStatus({ kind: 'ok', text: 'URL gespeichert' });
      void runCheck();
    } catch (err) {
      setStatus({ kind: 'error', text: message(err) });
    }
  };

  return (
    <section className="card">
      <div className="card-header"><h2 className="card-title">Discord Invite URL</h2></div>
      <div className="card-body">
        <form className="url-form" onSubmit={save} noValidate>
          <input type="url" className="url-input" placeholder="https://discord.gg/..." aria-label="Discord Invite URL"
            value={input} onChange={(e) => setInput(e.target.value)} />
          <button className="btn btn-primary" type="submit">Speichern</button>
        </form>
        <div className="hint-text">
          {current ? <>Aktuelle URL: <span className="text-soft">{current}</span></>
            : current === '' && <span className="text-italic">Noch keine URL gesetzt</span>}
        </div>
        <div className="url-status-bar" role="status">
          <span className={status.kind === 'ok' ? 'status-success' : status.kind === 'error' ? 'status-error' : ''}>
            {status.kind === 'ok' && '✓ '}{status.kind === 'error' && '✗ '}{status.text}
          </span>
        </div>
        <div className="url-check-row">
          <div className="url-check-status">
            <span className={'url-check-dot ' + (check === 'ok' ? 'ok' : check === 'error' ? 'error' : 'unknown')} />
            <span style={{ color: checkColors[check] }}>{checkLabels[check]}</span>
          </div>
          <button className="btn" type="button" onClick={runCheck} disabled={check === 'running'}>
            {check === 'running' ? 'Prüfe…' : 'Jetzt prüfen'}
          </button>
          <span className="url-check-time">{checkedAt && 'Zuletzt geprüft: ' + checkedAt}</span>
        </div>
      </div>
    </section>
  );
}

export function Dashboard({ meta }: { meta: Meta }) {
  return (
    <div className="dashboard-grid">
      <StatsPanel />
      <div className="dashboard-row">
        <QRCard meta={meta} />
        <InviteCard />
      </div>
    </div>
  );
}
