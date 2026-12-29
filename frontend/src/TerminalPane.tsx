import { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { rpc } from './rpc';

type Result = { data: string; closed: boolean; error: string };

export function TerminalPane({
  host,
  password,
  ready,
  visible,
  container,
  shell = 'sh',
  onConnectedChange,
}: {
  host: string;
  password: string;
  ready: boolean;
  visible: boolean;
  container?: string;
  shell?: 'sh' | 'bash';
  onConnectedChange?: (connected: boolean) => void;
}) {
  const mount = useRef<HTMLDivElement>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const secretRef = useRef(password);
  const sessionRef = useRef('');
  secretRef.current = password;

  const [active, setActive] = useState(false);
  const [status, setStatus] = useState('Disconnected');

  useEffect(() => {
    onConnectedChange?.(active && status === 'Connected');
  }, [active, status, onConnectedChange]);

  useEffect(() => {
    if (!visible || !mount.current?.clientWidth || !fitRef.current || !termRef.current) return;
    const timer = window.setTimeout(() => {
      if (!mount.current?.clientWidth || !fitRef.current || !termRef.current) return;
      fitRef.current.fit();
      if (sessionRef.current) {
        void rpc('ResizeTerminal', sessionRef.current, termRef.current.cols, termRef.current.rows).catch(() => {});
      }
      termRef.current.focus();
    }, 30);
    return () => window.clearTimeout(timer);
  }, [visible]);

  useEffect(() => {
    if (!active || !mount.current) return;
    const term = new Terminal({
      cursorBlink: true,
      scrollback: 5000,
      fontSize: 13,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
      theme: { background: '#0e141b', foreground: '#e3e9f1', cursor: '#70d1bd' },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(mount.current);
    fitRef.current = fit;
    termRef.current = term;
    if (mount.current.clientWidth) fit.fit();

    let disposed = false;
    let id = '';
    let timer: number | undefined;
    let chain = Promise.resolve();
    const fail = (e: unknown) => {
      if (!disposed) {
        setStatus(String(e));
        setActive(false);
      }
    };

    const input = term.onData((data) => {
      if (id && !disposed) {
        chain = chain
          .then(async () => {
            if (!disposed) await rpc('WriteTerminal', id, data);
          })
          .catch(fail);
      }
    });

    let resizeTimer: number | undefined;
    const observer = new ResizeObserver(() => {
      if (disposed || !mount.current?.clientWidth) return;
      fit.fit();
      window.clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(() => {
        if (id && !disposed) {
          void rpc('ResizeTerminal', id, term.cols, term.rows).catch(fail);
        }
      }, 120);
    });
    observer.observe(mount.current);

    async function poll() {
      if (disposed || !id) return;
      try {
        const r = await rpc<Result>('ReadTerminal', id);
        if (disposed) return;
        if (r.data) {
          term.write(Uint8Array.from(atob(r.data), (c) => c.charCodeAt(0)));
        }
        if (r.closed) {
          setStatus(r.error || 'Session ended');
          setActive(false);
          return;
        }
        timer = window.setTimeout(poll, 70);
      } catch (e) {
        fail(e);
      }
    }

    setStatus('Connecting…');
    const secret = secretRef.current;
    const openCall = container
      ? rpc<string>('OpenContainerTerminal', host, secret, container, shell, term.cols, term.rows)
      : rpc<string>('OpenTerminal', host, secret, term.cols, term.rows);

    openCall
      .then(async (session) => {
        if (disposed) {
          await rpc('CloseTerminal', session).catch(() => {});
          return;
        }
        id = session;
        sessionRef.current = session;
        setStatus('Connected');
        term.focus();
        await poll();
      })
      .catch(fail);

    return () => {
      disposed = true;
      sessionRef.current = '';
      fitRef.current = null;
      termRef.current = null;
      window.clearTimeout(timer);
      window.clearTimeout(resizeTimer);
      observer.disconnect();
      input.dispose();
      term.dispose();
      if (id) void rpc('CloseTerminal', id).catch(() => {});
    };
  }, [active, host, container, shell]);

  return (
    <section className="terminal-card">
      <div className="terminal-toolbar">
        <span aria-live="polite">
          {status === 'Connected' ? <span className="running">● {status}</span> : status}
        </span>
        <button
          type="button"
          className={active ? '' : 'primary'}
          disabled={active || !ready || !visible}
          onClick={() => setActive(true)}
        >
          {container ? 'Open container shell' : 'Connect SSH'}
        </button>
        <button
          type="button"
          disabled={!active}
          onClick={() => {
            setActive(false);
            setStatus('Disconnected');
          }}
        >
          Disconnect
        </button>
      </div>
      <div className="terminal-screen" ref={mount} aria-label="Interactive terminal output" />
      {!active && (
        <p className="muted">Enter credentials above and connect to open a remote shell.</p>
      )}
    </section>
  );
}
