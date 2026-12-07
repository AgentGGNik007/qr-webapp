import { CategoryScale, Chart, Filler, LinearScale, LineController, LineElement, PointElement, Tooltip } from 'chart.js';
import { useEffect, useRef, useState } from 'react';
import { api, type Period, type Stats } from '../api';
import { useTheme } from '../theme';
import { Drum } from './Drum';

Chart.register(CategoryScale, Filler, LinearScale, LineController, LineElement, PointElement, Tooltip);

type Mode = 'month' | 'week';

function useStats() {
  const [mode, setMode] = useState<Mode>('month');
  const [offset, setOffset] = useState(0);
  const [data, setData] = useState<(Stats & { mode: Mode; offset: number }) | null>(null);

  useEffect(() => {
    // Antworten überholter Anfragen werden verworfen
    let current = true;
    api<Stats>(`/api/stats?mode=${mode}&offset=${offset}`).then(
      (d) => { if (current) setData({ ...d, mode, offset }); },
      () => { if (current) setData(null); },
    );
    return () => { current = false; };
  }, [mode, offset]);

  return { mode, offset, data, setOffset, setMode: (m: Mode) => { setMode(m); setOffset(0); } };
}

function LineChart({ labels, values, name }: { labels: string[]; values: (number | null)[]; name: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const theme = useTheme();

  useEffect(() => {
    const css = getComputedStyle(document.documentElement);
    const color = css.getPropertyValue('--accent').trim();
    const text = css.getPropertyValue('--text').trim();
    const grid = css.getPropertyValue('--bg').trim();
    const chart = new Chart(canvas.current!, {
      type: 'line',
      data: {
        labels,
        datasets: [{
          data: values, borderColor: color, backgroundColor: color + '18', pointBackgroundColor: color,
          pointBorderColor: color, pointRadius: 3, pointHoverRadius: 5, tension: 0, spanGaps: false,
          fill: { target: { value: -0.5 }, above: color + '18' },
        }],
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        plugins: { legend: { display: false } },
        scales: {
          x: { grid: { color: grid }, ticks: { color: text } },
          y: {
            min: -0.5,
            suggestedMax: 1,
            grid: { color: grid },
            // Nur ganze Zahlen beschriften, die Schrittweite wächst mit den Werten
            ticks: { color: text, precision: 0, callback: (v) => (Number.isInteger(v) && Number(v) >= 0 ? v : '') },
            afterBuildTicks: (axis) => {
              const step = Math.max(1, Math.ceil(axis.max / 8));
              axis.ticks = Array.from({ length: Math.floor(axis.max / step) + 1 }, (_, i) => ({ value: i * step }));
            },
          },
        },
      },
    });
    return () => chart.destroy();
  }, [labels, values, theme]);

  return (
    <div className="chart-wrap">
      <canvas ref={canvas} role="img" aria-label={name} />
    </div>
  );
}

const noLabels: string[] = [];
const noValues: (number | null)[] = [];

function Controls({ stats }: { stats: ReturnType<typeof useStats> }) {
  const { mode, offset, data, setOffset, setMode } = stats;
  const periods = data?.mode === mode ? data.periods : [];
  const min = data ? (mode === 'month' ? data.min_month_offset : data.min_week_offset) : 0;
  const current: Period | undefined = periods.find((p) => p.offset === offset);
  const name = (p: Period) => (mode === 'month' ? p.month! : p.kw_label!);

  // Gibt es die Kombination nicht, gilt die nächstliegende im gewählten Jahr
  const choose = (main: string, year: number) => {
    const inYear = periods.filter((p) => p.year === year);
    const hit = inYear.find((p) => name(p) === main)
      ?? [...inYear].sort((a, b) => Math.abs(a.offset - offset) - Math.abs(b.offset - offset))[0];
    if (hit) setOffset(hit.offset);
  };

  return (
    <div className="chart-controls">
      <div className="chart-nav">
        <button className="chart-nav-btn" type="button" aria-label="Zurück" disabled={offset <= min}
          onClick={() => setOffset(offset - 1)}>←</button>
        <Drum label="Zeitraum wählen" values={[...new Set(periods.map(name))]} value={current ? name(current) : ''}
          onChange={(v) => current && choose(v, current.year)} />
        <Drum label="Jahr wählen" values={[...new Set(periods.map((p) => String(p.year)))]} value={current ? String(current.year) : ''}
          onChange={(v) => current && choose(name(current), Number(v))} />
        <button className="chart-nav-btn" type="button" aria-label="Vor" disabled={offset >= 0}
          onClick={() => setOffset(offset + 1)}>→</button>
        <button className="chart-nav-btn" type="button" disabled={offset >= 0} onClick={() => setOffset(0)}>Heute</button>
      </div>
      <div className="chart-toggle">
        {(['month', 'week'] as const).map((m) => (
          <button key={m} type="button" className={'chart-toggle-btn' + (mode === m ? ' active' : '')} onClick={() => setMode(m)}>
            {m === 'month' ? 'Monat' : 'Woche'}
          </button>
        ))}
      </div>
    </div>
  );
}

function Compare() {
  const stats = useStats();
  return (
    <section className="card">
      <div className="card-body">
        <Controls stats={stats} />
        <LineChart name="Vergleich" labels={stats.data?.labels ?? noLabels} values={stats.data?.values ?? noValues} />
      </div>
    </section>
  );
}

export function StatsPanel() {
  const stats = useStats();
  const [compare, setCompare] = useState(false);
  const { data, mode, offset } = stats;
  const value = (n: number | undefined) => (data?.shlink_available ? n : '–');
  const periodLabel = offset === 0 ? (mode === 'month' ? 'Dieser Monat' : 'Diese Woche') : data?.period_title;

  return (
    <>
      <section className="card">
        <div className="card-header">
          <h2 className="card-title">Statistik</h2>
          <button className={'btn' + (compare ? ' is-active' : '')} type="button" onClick={() => setCompare(!compare)}>Vergleich</button>
        </div>
        <div className="card-body">
          <div className="stats-grid">
            <div className="stat-item">
              <span className="stat-value" data-testid="stat-total">{value(data?.total) ?? '–'}</span>
              <span className="stat-label">Scans gesamt</span>
            </div>
            <div className="stat-item">
              <span className="stat-value" data-testid="stat-period">{value(data?.period) ?? '–'}</span>
              <span className="stat-label">{periodLabel}</span>
            </div>
            <div className="stat-item">
              <span className="stat-value" data-testid="stat-today">{value(data?.today) ?? '–'}</span>
              <span className="stat-label">Heute</span>
            </div>
          </div>
          {data && !data.shlink_available && <p className="status-error">Die Statistik ist gerade nicht erreichbar.</p>}
          <Controls stats={stats} />
          <LineChart name="Scans im Zeitraum" labels={data?.labels ?? noLabels} values={data?.values ?? noValues} />
        </div>
      </section>
      {compare && <Compare />}
    </>
  );
}
