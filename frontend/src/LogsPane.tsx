import { useEffect, useRef, useState } from 'react';
import { rpc } from './rpc';
import type { LogStreamChunk } from './types';

const MAX_UI_LINES = 5000;

export function LogsPane({
  host,
  secret,
  container,
  onClose,
}: {
  host: string;
  secret: string;
  container: string;
  onClose: () => void;
}) {
  const [streaming, setStreaming] = useState(true);
  const [follow, setFollow] = useState(true);
  const [tail, setTail] = useState(200);
  const [lines, setLines] = useState<string[]>([]);
  const [dropped, setDropped] = useState(0);
  const [error, setError] = useState('');
  const [status, setStatus] = useState('Connecting…');
  const [filter, setFilter] = useState('');
  const [epoch, setEpoch] = useState(0);
  const view = useRef<HTMLPreElement>(null);
  const secretRef = useRef(secret);
  secretRef.current = secret;

  useEffect(() => {
    if (!streaming) {
      setStatus('Paused');
      return;
    }
    let stopped = false;
    let streamId = '';
    let seq = 0;
    let timer: number | undefined;

    async function poll() {
      if (stopped || !streamId) return;
      try {
        const chunk = await rpc<LogStreamChunk>('ReadLogStream', streamId, seq);
        if (stopped) return;
        seq = chunk.nextSeq;
        if (chunk.dropped > 0) {
          setDropped((prev) => prev + chunk.dropped);
        }
        if (chunk.lines.length > 0) {
          setLines((prev) => {
            const combined = prev.concat(chunk.lines);
            return combined.length > MAX_UI_LINES ? combined.slice(combined.length - MAX_UI_LINES) : combined;
          });
        }
        if (chunk.closed) {
          setStatus(chunk.error ? `Closed: ${chunk.error}` : 'Stream ended');
          setStreaming(false);
          return;
        }
        setStatus('Live streaming');
        timer = window.setTimeout(poll, 250);
      } catch (e) {
        if (!stopped) {
          setError(String(e));
          setStatus('Error');
          setStreaming(false);
        }
      }
    }

    setError('');
    setStatus('Connecting…');
    rpc<string>('OpenLogStream', host, secretRef.current, container, tail)
      .then((id) => {
        if (stopped) {
          void rpc('CloseLogStream', id).catch(() => {});
          return;
        }
        streamId = id;
        setStatus('Live streaming');
        void poll();
      })
      .catch((e) => {
        if (!stopped) {
          setError(String(e));
          setStatus('Error');
          setStreaming(false);
        }
      });

    return () => {
      stopped = true;
      window.clearTimeout(timer);
      if (streamId) void rpc('CloseLogStream', streamId).catch(() => {});
    };
  }, [host, container, tail, streaming, epoch]);

  useEffect(() => {
    if (follow && view.current) {
      view.current.scrollTop = view.current.scrollHeight;
    }
  }, [lines, follow]);

  const needle = filter.toLowerCase();
  const visibleLines = needle ? lines.filter((l) => l.toLowerCase().includes(needle)) : lines;

  return (
    <section className="log" aria-label="Container live logs">
      <div className="actions">
        <b>Container logs</b>
        <span className={status === 'Live streaming' ? 'pill' : 'pill warn'}>{status}</span>
        <select
          aria-label="Initial tail lines"
          value={tail}
          onChange={(e) => {
            setLines([]);
            setDropped(0);
            setTail(Number(e.target.value));
            setEpoch((v) => v + 1);
          }}
        >
          {[100, 200, 500, 1000].map((n) => (
            <option key={n} value={n}>
              Tail {n}
            </option>
          ))}
        </select>
        <button type="button" onClick={() => setStreaming((v) => !v)}>
          {streaming ? 'Pause stream' : 'Resume stream'}
        </button>
        <button
          type="button"
          onClick={() => {
            setLines([]);
            setDropped(0);
            setStreaming(true);
            setEpoch((v) => v + 1);
          }}
        >
          Reconnect
        </button>
        <button type="button" onClick={() => setFollow((v) => !v)}>
          {follow ? 'Stop auto-scroll' : 'Auto-scroll'}
        </button>
        <button
          type="button"
          onClick={() => {
            setLines([]);
            setDropped(0);
          }}
        >
          Clear
        </button>
        <input
          aria-label="Filter log lines"
          value={filter}
          placeholder="Filter log lines…"
          onChange={(e) => setFilter(e.target.value)}
        />
        <button type="button" onClick={onClose}>
          Close
        </button>
      </div>
      {dropped > 0 && (
        <p className="warning">
          Buffer dropped {dropped} older lines to stay within the 4 MiB / 5000-line memory bound.
        </p>
      )}
      {error && (
        <div role="alert" className="error">
          <span>{error}</span>
        </div>
      )}
      <pre ref={view}>{visibleLines.join('\n')}</pre>
      <small>
        Lossless incremental stream using bounded ring buffer (up to 5,000 lines / 4 MiB). Logs may contain secrets.
      </small>
    </section>
  );
}
