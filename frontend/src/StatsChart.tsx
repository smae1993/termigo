import type { ResourceTable } from './types';

export type StatsSample = {
  ts: string;
  cpuTotal: number;
  memAvg: number;
  containers: number;
};

export function parsePercent(raw: string): number {
  const n = Number.parseFloat(raw.replace('%', '').trim());
  return Number.isFinite(n) && n >= 0 ? n : 0;
}

export function summarizeStats(table: ResourceTable): StatsSample {
  let cpuTotal = 0;
  let memSum = 0;
  for (const row of table.rows) {
    cpuTotal += parsePercent(row[1] ?? '0');
    memSum += parsePercent(row[3] ?? '0');
  }
  const now = new Date();
  return {
    ts: now.toLocaleTimeString([], { hour12: false }),
    cpuTotal: Number(cpuTotal.toFixed(2)),
    memAvg: table.rows.length ? Number((memSum / table.rows.length).toFixed(2)) : 0,
    containers: table.rows.length,
  };
}

function Sparkline({
  title,
  values,
  unit,
  color,
}: {
  title: string;
  values: number[];
  unit: string;
  color: string;
}) {
  const width = 320;
  const height = 100;
  const pad = 10;
  const maxVal = Math.max(10, ...values);
  const points = values
    .map((v, i) => {
      const x =
        values.length <= 1 ? width - pad : pad + (i / (values.length - 1)) * (width - pad * 2);
      const y = height - pad - (v / maxVal) * (height - pad * 2);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');
  const latest = values.length ? values[values.length - 1] : 0;

  return (
    <div className="chart-card">
      <div className="ops-header">
        <strong>{title}</strong>
        <span>
          {latest.toFixed(1)}
          {unit} <small>(peak {maxVal.toFixed(1)}{unit})</small>
        </span>
      </div>
      <svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={`${title}: latest ${latest}${unit}`}>
        <line x1={pad} y1={height - pad} x2={width - pad} y2={height - pad} stroke="#2b3847" strokeWidth="1" />
        <line x1={pad} y1={pad} x2={width - pad} y2={pad} stroke="#202a36" strokeWidth="1" strokeDasharray="3 3" />
        {values.length > 0 && (
          <polyline fill="none" stroke={color} strokeWidth="2.5" strokeLinejoin="round" points={points} />
        )}
      </svg>
    </div>
  );
}

export function StatsChart({
  history,
  autoPoll,
  onToggleAutoPoll,
}: {
  history: StatsSample[];
  autoPoll: boolean;
  onToggleAutoPoll: () => void;
}) {
  return (
    <div>
      <div className="actions">
        <button type="button" onClick={onToggleAutoPoll}>
          {autoPoll ? 'Pause auto-sample (5s)' : 'Auto-sample (5s)'}
        </button>
        <small>
          {history.length} sample{history.length === 1 ? '' : 's'} recorded in memory (max 60).
        </small>
      </div>
      <div className="charts-grid">
        <Sparkline
          title="Total CPU across containers"
          values={history.map((s) => s.cpuTotal)}
          unit="%"
          color="#70d1bd"
        />
        <Sparkline
          title="Average memory usage"
          values={history.map((s) => s.memAvg)}
          unit="%"
          color="#7cb4f5"
        />
      </div>
    </div>
  );
}
