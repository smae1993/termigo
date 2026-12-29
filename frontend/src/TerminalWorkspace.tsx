import { useCallback, useState } from 'react';
import { TerminalPane } from './TerminalPane';

export function TerminalWorkspace({
  host,
  password,
  ready,
  visible,
}: {
  host: string;
  password: string;
  ready: boolean;
  visible: boolean;
}) {
  const [tabs, setTabs] = useState([1]);
  const [current, setCurrent] = useState(1);
  const [next, setNext] = useState(2);
  const [connectedTabs, setConnectedTabs] = useState<Record<number, boolean>>({});

  const onStatus = useCallback((id: number, connected: boolean) => {
    setConnectedTabs((prev) => (prev[id] === connected ? prev : { ...prev, [id]: connected }));
  }, []);

  function remove(id: number) {
    const rest = tabs.filter((t) => t !== id);
    setTabs(rest);
    setConnectedTabs((prev) => {
      const nextMap = { ...prev };
      delete nextMap[id];
      return nextMap;
    });
    if (id === current) setCurrent(rest[0] ?? 0);
  }

  return (
    <div hidden={!visible}>
      <div className="actions" role="tablist" aria-label="Terminal tabs">
        {tabs.map((t) => (
          <span className="terminal-tab" key={t}>
            <button
              type="button"
              role="tab"
              aria-selected={current === t}
              className={current === t ? 'active' : ''}
              onClick={() => setCurrent(t)}
            >
              {connectedTabs[t] ? '● ' : ''}Terminal {t}
            </button>
            <button
              type="button"
              aria-label={`Close terminal ${t}`}
              className="btn-compact"
              onClick={() => remove(t)}
            >
              ×
            </button>
          </span>
        ))}
        <button
          type="button"
          disabled={tabs.length >= 8}
          onClick={() => {
            setTabs([...tabs, next]);
            setCurrent(next);
            setNext(next + 1);
          }}
        >
          ＋ New terminal
        </button>
      </div>
      {!tabs.length && (
        <section className="empty">
          <p>No terminal tabs open for this host.</p>
          <button
            type="button"
            className="primary"
            onClick={() => {
              setTabs([next]);
              setCurrent(next);
              setNext(next + 1);
            }}
          >
            Open terminal
          </button>
        </section>
      )}
      {tabs.map((t) => (
        <div hidden={current !== t} key={t}>
          <TerminalPane
            host={host}
            password={password}
            ready={ready}
            visible={visible && current === t}
            onConnectedChange={(connected) => onStatus(t, connected)}
          />
        </div>
      ))}
    </div>
  );
}
