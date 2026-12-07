import { useState, type FormEvent } from 'react';
import { api, message } from '../api';

const errors: Record<string, string> = {
  einladung: 'Diese Einladung ist ungültig oder abgelaufen.',
  abgelehnt: 'Die Anmeldung mit diesem Konto ist nicht möglich.',
  anmeldung: 'Die Anmeldung ist fehlgeschlagen. Bitte erneut versuchen.',
  limit: 'Zu viele Versuche. Bitte später erneut.',
  dienst: 'Der Anmeldedienst ist gerade nicht erreichbar.',
};

export function Login() {
  const [error, setError] = useState(errors[new URLSearchParams(location.search).get('fehler') ?? ''] ?? '');
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setBusy(true);
    setError('');
    try {
      await api('/auth/login', { json: { username: form.get('username'), password: form.get('password') } });
      location.assign('/einladungen/');
    } catch (err) {
      setError(message(err));
      setBusy(false);
    }
  };

  return (
    <div className="error-wrap centered">
      <section className="card">
        <div className="card-body">
          {error && <p className="status-error text-center" role="alert">{error}</p>}
          <a className="btn btn-primary" href="/auth/google/login">Mit Google anmelden</a>
          <details className="first-admin">
            <summary>Erstanmeldung (nur Einladungen)</summary>
            <form className="stack" onSubmit={submit}>
              <input className="url-input" name="username" placeholder="Benutzername" aria-label="Benutzername" autoComplete="username" required />
              <input className="url-input" name="password" type="password" placeholder="Passwort" aria-label="Passwort" autoComplete="current-password" required />
              <button className="btn" type="submit" disabled={busy}>Anmelden</button>
            </form>
          </details>
        </div>
      </section>
    </div>
  );
}
