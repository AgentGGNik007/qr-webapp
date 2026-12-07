/** Zeigt einen Rechtstext aus docs/rechtstexte (eigene, statische Quelle aus dem Repo). */
export function LegalText({ date, html }: { date: string; html: string }) {
  return (
    <section className="card privacy-card">
      <div className="card-header">
        <span className="card-subtitle"><strong>Stand:</strong> {date}</span>
      </div>
      <div className="card-body privacy-content" dangerouslySetInnerHTML={{ __html: html }} />
    </section>
  );
}
