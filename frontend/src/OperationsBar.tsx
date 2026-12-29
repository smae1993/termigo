import { rpc } from './rpc';
import type { Host, OperationInfo, TransferInfo } from './types';

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GiB`;
}

export function OperationsBar({
  hosts,
  operations,
  transfers,
  onRefresh,
  onError,
}: {
  hosts: Host[];
  operations: OperationInfo[];
  transfers: TransferInfo[];
  onRefresh: () => void;
  onError: (msg: string) => void;
}) {
  if (!operations.length && !transfers.length) return null;

  const hostName = (id: string) => hosts.find((h) => h.id === id)?.name ?? id.slice(0, 8);
  const runningOps = operations.filter((o) => o.status === 'running').length;
  const activeTransfers = transfers.filter((t) => t.status === 'queued' || t.status === 'running').length;
  const hasCompleted =
    operations.some((o) => o.status !== 'running') ||
    transfers.some((t) => t.status !== 'queued' && t.status !== 'running');

  async function cancelOp(id: string) {
    try {
      await rpc('CancelOperation', id);
      onRefresh();
    } catch (e) {
      onError(String(e));
    }
  }

  async function cancelTransfer(id: string) {
    try {
      await rpc('CancelTransfer', id);
      onRefresh();
    } catch (e) {
      onError(String(e));
    }
  }

  async function clearFinished() {
    try {
      await Promise.all([rpc('ClearCompletedOperations'), rpc('ClearCompletedTransfers')]);
      onRefresh();
    } catch (e) {
      onError(String(e));
    }
  }

  return (
    <section className="ops-bar" aria-label="Background operations and transfers" aria-live="polite">
      <div className="ops-header">
        <strong>
          Activity: {runningOps} running ops · {activeTransfers} active transfers
        </strong>
        {hasCompleted && (
          <button type="button" className="btn-compact" onClick={() => void clearFinished()}>
            Clear finished
          </button>
        )}
      </div>
      <div className="ops-list">
        {operations.slice(0, 6).map((op) => (
          <div key={op.id} className={`ops-item status-${op.status}`}>
            <span className="ops-badge">{op.status}</span>
            <span className="ops-desc">
              <b>{hostName(op.hostId)}</b> · {op.kind} {op.action} <code>{op.target}</code>
              {op.destructive && op.status === 'running' ? ' (destructive)' : ''}
              {op.message ? ` — ${op.message}` : ''}
            </span>
            {op.status === 'running' && (
              <button type="button" className="btn-compact danger" onClick={() => void cancelOp(op.id)}>
                Cancel
              </button>
            )}
          </div>
        ))}
        {transfers.slice(0, 6).map((tr) => {
          const pct = tr.totalBytes > 0 ? Math.min(100, Math.round((tr.bytes / tr.totalBytes) * 100)) : 0;
          return (
            <div key={tr.id} className={`ops-item status-${tr.status}`}>
              <span className="ops-badge">{tr.direction}</span>
              <span className="ops-desc">
                <b>{hostName(tr.hostId)}</b> · <code>{tr.direction === 'upload' ? tr.remotePath : tr.localPath}</code>{' '}
                <small>
                  {formatBytes(tr.bytes)}
                  {tr.totalBytes > 0 ? ` / ${formatBytes(tr.totalBytes)} (${pct}%)` : ''} · {tr.status}
                  {tr.error ? ` — ${tr.error}` : ''}
                </small>
                {(tr.status === 'running' || tr.status === 'queued') && tr.totalBytes > 0 && (
                  <progress max={tr.totalBytes} value={tr.bytes} aria-label={`Transfer progress ${pct}%`} />
                )}
              </span>
              {(tr.status === 'running' || tr.status === 'queued') && (
                <button type="button" className="btn-compact danger" onClick={() => void cancelTransfer(tr.id)}>
                  Cancel
                </button>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
