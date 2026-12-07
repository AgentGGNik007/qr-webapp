import { useEffect, useState } from 'react';
import { api, message, type QRItem } from '../api';

export function Library() {
  const [data, setData] = useState<{ items: QRItem[]; limit: number } | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    api<{ items: QRItem[]; limit: number }>('/api/qr').then(setData, (e) => setError(message(e)));
  }, []);

  return (
    <section className="card">
      <div className="card-header">
        <h2 className="card-title">Gespeicherte QR-Codes</h2>
        {data && <span className="card-subtitle">{data.items.length} / {data.limit}</span>}
      </div>
      <div className="card-body">
        {error && <p className="status-error">{error}</p>}
        {data && data.items.length === 0 && <p className="text-muted">Noch keine QR-Codes generiert.</p>}
        <div className="bib-grid">
          {data?.items.map((item, i) => (
            <div key={item.stamp} className="bib-item card">
              <img src={item.png} alt={'QR-Code ' + item.label} className="qr-image" />
              <div className="bib-meta">
                {i === 0 && <span className="bib-badge">Aktuell</span>}
                <span className="bib-date">{item.label}</span>
              </div>
              <div className="bib-actions">
                <a href={item.png + '?download'} download className="btn">PNG</a>
                <a href={item.svg + '?download'} download className="btn">SVG</a>
              </div>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
