import { useState } from 'react';

/** Fehlerseite ohne automatische Weiterleitung. */
export function Hint({ url }: { url: string }) {
  const [status, setStatus] = useState('');

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setStatus('Link kopiert');
    } catch {
      setStatus('Kopieren nicht möglich. Bitte den Link markieren und kopieren.');
    }
  };

  return (
    <div className="error-wrap centered">
      <div className="card text-center">
        <div className="card-body">
          <p className="error-icon">⚠️</p>
          <h2 className="card-title error-title">QR-Code funktioniert aktuell nicht</h2>
          <p className="error-text">Bitte Link kopieren und im Browser öffnen.</p>
          <p className="url-pill selectable">{url}</p>
          <button type="button" className="btn btn-primary" onClick={copy}>Link kopieren</button>
          <p className="hint-text" role="status">{status}</p>
          <a href={url} rel="noopener noreferrer">Link öffnen</a>
        </div>
      </div>
    </div>
  );
}
