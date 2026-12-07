import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { api, message, type Invitation } from '../api';

const time = (unix: number) =>
  new Date(unix * 1000).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Europe/Berlin' });

export function Invitations() {
  const [items, setItems] = useState<Invitation[]>([]);
  const [now, setNow] = useState(0);
  const [email, setEmail] = useState('');
  const [status, setStatus] = useState({ ok: true, text: '' });
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    const data = await api<{ items: Invitation[]; now: number }>('/api/invitations').catch(() => null);
    if (data) { setItems(data.items); setNow(data.now); }
  }, []);
  useEffect(() => { void load(); }, [load]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setStatus({ ok: true, text: 'Wird versendet…' });
    try {
      await api('/api/invitations', { json: { email } });
      setStatus({ ok: true, text: 'Einladung versendet' });
      setEmail('');
    } catch (err) {
      setStatus({ ok: false, text: message(err) });
    }
    setBusy(false);
    await load();
  };

  const state = (i: Invitation) =>
    i.used ? 'angenommen' : i.expires_at <= now ? 'abgelaufen' : i.sent ? 'offen' : 'nicht versendet';

  return (
    <>
      <section className="card">
        <div className="card-header"><h2 className="card-title">Einladung verschicken</h2></div>
        <div className="card-body">
          <form className="url-form" onSubmit={submit}>
            <input className="url-input" type="email" required placeholder="name@example.org" aria-label="E-Mail-Adresse"
              value={email} onChange={(e) => setEmail(e.target.value)} />
            <button className="btn btn-primary" type="submit" disabled={busy}>Einladen</button>
          </form>
          <p className={'text-center ' + (status.ok ? 'status-success' : 'status-error')} role="status">{status.text}</p>
          <p className="hint-text">Der Link ist 3 Stunden gültig und nur einmal verwendbar.</p>
        </div>
      </section>
      <section className="card">
        <div className="card-header"><h2 className="card-title">Letzte Einladungen</h2></div>
        <div className="card-body">
          {items.length === 0 ? <p className="text-muted">Noch keine Einladungen.</p> : (
            <div className="table-wrap">
              <table className="table">
                <thead><tr><th>Adresse</th><th>Erstellt</th><th>Versand</th><th>Status</th></tr></thead>
                <tbody>
                  {items.map((i) => (
                    <tr key={i.id}>
                      <td>{i.email}</td>
                      <td>{time(i.created_at)}</td>
                      <td>{i.sent ? 'bestätigt' : 'nicht bestätigt'}</td>
                      <td>{state(i)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </section>
    </>
  );
}
