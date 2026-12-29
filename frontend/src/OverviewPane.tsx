import { useState } from 'react';
import { rpc } from './rpc';

export function OverviewPane({
  host,
  secret,
  ready,
}: {
  host: string;
  secret: string;
  ready: boolean;
}) {
  const [output, setOutput] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function refresh() {
    setBusy(true);
    setError('');
    try {
      setOutput(await rpc<string>('HostOverview', host, secret));
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="table">
      <h2>Host overview</h2>
      <div className="actions">
        <button type="button" className="primary" disabled={busy || !ready} onClick={() => void refresh()}>
          {busy ? 'Loading…' : 'Refresh snapshot'}
        </button>
      </div>
      {error && (
        <div role="alert" className="error">
          <span>{error}</span>
        </div>
      )}
      {output && <pre className="output">{output}</pre>}
      <p className="muted">Point-in-time Linux server information over SSH. No remote agent required.</p>
    </section>
  );
}
