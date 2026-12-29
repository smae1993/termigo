import { useEffect, useState } from 'react';
import { rpc } from './rpc';
import type { Tunnel } from './types';

export function TunnelsPane({
  host,
  secret,
  ready,
  onChanged,
}: {
  host: string;
  secret: string;
  ready: boolean;
  onChanged?: () => void;
}) {
  const [rows, setRows] = useState<Tunnel[]>([]);
  const [local, setLocal] = useState(0);
  const [remote, setRemote] = useState('127.0.0.1');
  const [port, setPort] = useState(5432);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function refresh() {
    setRows(await rpc<Tunnel[]>('Tunnels'));
  }

  useEffect(() => {
    void refresh().catch((e) => setError(String(e)));
    const timer = window.setInterval(() => void refresh().catch(() => {}), 3000);
    return () => window.clearInterval(timer);
  }, []);

  async function act(fn: () => Promise<unknown>) {
    setBusy(true);
    setError('');
    try {
      await fn();
      await refresh();
      onChanged?.();
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="table">
      <h2>SSH local port forwarding</h2>
      <p className="muted">
        Listeners bind strictly to <code>127.0.0.1</code>. Use <code>0</code> for an automatic local port.
        Forwarding remains active across tab/host switches until stopped or Termigo exits.
      </p>
      <div className="transfer">
        <label>
          Local port
          <input
            type="number"
            min={0}
            max={65535}
            value={local}
            onChange={(e) => setLocal(Number(e.target.value))}
          />
        </label>
        <label>
          Destination host from SSH server
          <input value={remote} onChange={(e) => setRemote(e.target.value)} />
        </label>
        <label>
          Destination port
          <input
            type="number"
            min={1}
            max={65535}
            value={port}
            onChange={(e) => setPort(Number(e.target.value))}
          />
        </label>
        <div className="actions">
          <button
            type="button"
            className="primary"
            disabled={busy || !ready}
            onClick={() => void act(() => rpc('StartTunnel', host, secret, local, remote, port))}
          >
            Start tunnel
          </button>
        </div>
      </div>
      {error && (
        <div role="alert" className="error">
          <span>{error}</span>
        </div>
      )}
      <table>
        <thead>
          <tr>
            <th>Local endpoint</th>
            <th>Remote endpoint</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {rows
            .filter((t) => t.hostId === host)
            .map((t) => (
              <tr key={t.id}>
                <td>
                  <code>{t.local}</code>
                </td>
                <td>
                  <code>{t.remote}</code>
                </td>
                <td>
                  <button
                    type="button"
                    className="danger btn-compact"
                    disabled={busy}
                    onClick={() => void act(() => rpc('StopTunnel', t.id))}
                  >
                    Stop
                  </button>
                </td>
              </tr>
            ))}
        </tbody>
      </table>
      {!rows.some((t) => t.hostId === host) && <p className="muted">No active tunnels for this host.</p>}
      <p className="muted">{rows.length} active tunnel(s) across all hosts.</p>
    </section>
  );
}
