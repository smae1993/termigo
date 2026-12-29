import React, { useCallback, useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { rpc } from './rpc';
import { TerminalWorkspace } from './TerminalWorkspace';
import { FilesPane } from './FilesPane';
import { ComposePane } from './ComposePane';
import { TerminalPane } from './TerminalPane';
import { TunnelsPane } from './TunnelsPane';
import { OverviewPane } from './OverviewPane';
import { LogsPane } from './LogsPane';
import { OperationsBar } from './OperationsBar';
import { ConfirmDialog } from './ConfirmDialog';
import { StatsChart, summarizeStats, type StatsSample } from './StatsChart';
import type {
  ConnectionInfo,
  Container,
  DialogRequest,
  Host,
  HostKeyInfo,
  OperationInfo,
  Project,
  ResourceTable,
  Tab,
  TransferInfo,
  VaultInfo,
} from './types';
import './style.css';

const tabs: Record<Tab, string> = {
  overview: 'Overview',
  tunnels: 'SSH tunnels',
  stack: 'Stack editor',
  terminal: 'SSH terminal',
  files: 'SFTP files',
  containers: 'Containers',
  compose: 'Compose projects',
  images: 'Images',
  networks: 'Networks',
  volumes: 'Volumes',
  stats: 'Resource usage',
};
const dedicated = (tab: Tab) => ['overview', 'tunnels', 'terminal', 'files', 'stack'].includes(tab);
const blank: Host = {
  id: '',
  name: '',
  address: '',
  port: 22,
  user: 'root',
  fingerprint: '',
  auth: 'password',
  keyPath: '',
};

function App() {
  const [hosts, setHosts] = useState<Host[]>([]);
  const [selected, setSelected] = useState('');
  const [mountedHosts, setMountedHosts] = useState<string[]>([]);
  const [draft, setDraft] = useState<Host | null>(null);
  const [modalError, setModalError] = useState('');

  // Store per-host secrets only in React memory (never persisted unless explicitly saved to OS vault).
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [savedInVault, setSavedInVault] = useState<Record<string, boolean>>({});
  const [vaultInfo, setVaultInfo] = useState<VaultInfo>({ available: true, backend: 'OS keyring', message: '' });

  const [containers, setContainers] = useState<Container[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [tab, setTab] = useState<Tab>('overview');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [logs, setLogs] = useState<string | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [logTarget, setLogTarget] = useState('');
  const [search, setSearch] = useState('');
  const [stackProject, setStackProject] = useState('');
  const [execTarget, setExecTarget] = useState('');
  const [execShell, setExecShell] = useState<'sh' | 'bash'>('sh');
  const [resources, setResources] = useState<ResourceTable>({ columns: [], rows: [] });
  const [projectFilter, setProjectFilter] = useState('');
  const [statsHistory, setStatsHistory] = useState<StatsSample[]>([]);
  const [statsAutoPoll, setStatsAutoPoll] = useState(false);

  const [connections, setConnections] = useState<ConnectionInfo[]>([]);
  const [operations, setOperations] = useState<OperationInfo[]>([]);
  const [transfers, setTransfers] = useState<TransferInfo[]>([]);
  const [dialog, setDialog] = useState<DialogRequest | null>(null);

  // Registry auth state (ephemeral, never stored).
  const [regHost, setRegHost] = useState('');
  const [regUser, setRegUser] = useState('');
  const [regPass, setRegPass] = useState('');

  // Volume backup/restore state.
  const [backupVol, setBackupVol] = useState('');
  const [backupPath, setBackupPath] = useState('/tmp/volume-backup.tar.gz');
  const [helperImage, setHelperImage] = useState('alpine:3.21');

  const host = hosts.find((h) => h.id === selected);
  const password = selected ? (secrets[selected] ?? '') : '';
  const pinned = !!host?.fingerprint;
  const ready = !!host && pinned && (host.auth === 'key' || !!password);
  const activeConn = connections.find((c) => c.hostId === selected);

  const setPasswordFor = (hostId: string, value: string) => {
    setSecrets((prev) => ({ ...prev, [hostId]: value }));
  };

  const refreshActivity = useCallback(async () => {
    try {
      const [ops, trs, conns] = await Promise.all([
        rpc<OperationInfo[]>('ActiveOperations'),
        rpc<TransferInfo[]>('Transfers'),
        rpc<ConnectionInfo[]>('Connections'),
      ]);
      setOperations(ops || []);
      setTransfers(trs || []);
      setConnections(conns || []);
    } catch {
      // Ignore transient shutdown errors during polling.
    }
  }, []);

  useEffect(() => {
    void refreshActivity();
    const timer = window.setInterval(() => void refreshActivity(), 2000);
    return () => window.clearInterval(timer);
  }, [refreshActivity]);

  useEffect(() => {
    void rpc<VaultInfo>('VaultStatus')
      .then((info) => setVaultInfo(info))
      .catch(() => {});
    void loadHosts().catch((e) => setError(String(e)));
  }, []);

  useEffect(() => {
    if (!draft) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        setDraft(null);
        setModalError('');
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [draft]);

  useEffect(() => {
    if (!selected || !vaultInfo.available) return;
    void rpc<boolean>('HasCredential', selected)
      .then((has) => setSavedInVault((prev) => ({ ...prev, [selected]: has })))
      .catch(() => {});
  }, [selected, vaultInfo.available]);

  async function loadHosts() {
    setHosts((await rpc<Host[]>('Hosts')) || []);
  }

  async function perform(task: () => Promise<void>) {
    setBusy(true);
    setError('');
    try {
      await task();
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
      void refreshActivity();
    }
  }

  function select(id: string) {
    setSelected(id);
    if (id) {
      setMountedHosts((prev) => (prev.includes(id) ? prev : [...prev, id]));
    }
    setLogTarget('');
    setSearch('');
    setExecTarget('');
    setStackProject('');
    setProjectFilter('');
    setContainers([]);
    setProjects([]);
    setResources({ columns: [], rows: [] });
    setStatsHistory([]);
    setStatsAutoPoll(false);
    setLogs(null);
    setLoaded(false);
    setError('');
    setRegPass('');
  }

  const refresh = useCallback(
    async (which: Tab = tab, filter = projectFilter) => {
      if (!selected || dedicated(which)) return;
      const secret = secrets[selected] ?? '';
      if (which === 'containers') {
        setContainers(
          ((filter
            ? await rpc<Container[]>('ProjectContainers', selected, secret, filter)
            : await rpc<Container[]>('Containers', selected, secret)) || []),
        );
      } else if (which === 'compose') {
        setProjects((await rpc<Project[]>('Projects', selected, secret)) || []);
      } else {
        const tbl = await rpc<ResourceTable>('DockerResources', selected, secret, which);
        setResources(tbl);
        if (which === 'stats') {
          const sample = summarizeStats(tbl);
          setStatsHistory((prev) => [...prev, sample].slice(-60));
        }
      }
      setLoaded(true);
    },
    [selected, tab, projectFilter, secrets],
  );

  useEffect(() => {
    if (!statsAutoPoll || tab !== 'stats' || !ready) return;
    const timer = window.setInterval(() => {
      void refresh('stats').catch(() => setStatsAutoPoll(false));
    }, 5000);
    return () => window.clearInterval(timer);
  }, [statsAutoPoll, tab, ready, refresh]);

  function resourceAction(kind: string, verb: string, target?: string) {
    const run = (value: string) => {
      const dangerous = verb === 'remove';
      setDialog({
        title: `${verb} ${kind.slice(0, -1)}`,
        message: `${verb} "${value}" on ${host?.name}?${kind === 'volumes' && dangerous ? '\n\nRemoving a volume permanently deletes its data.' : ''}`,
        confirmLabel: verb === 'remove' ? 'Remove' : verb === 'pull' ? 'Pull' : 'Create',
        danger: dangerous,
        requireMatchText: kind === 'volumes' && dangerous ? value : undefined,
        onConfirm: () => {
          void perform(async () => {
            const output = await rpc<string>('DockerResourceAction', selected, password, kind, verb, value);
            await refresh();
            setLogs(output || 'Completed');
          });
        },
      });
    };

    if (target) {
      run(target);
      return;
    }
    setDialog({
      title: kind === 'images' ? 'Pull image' : `Create ${kind.slice(0, -1)}`,
      message: `Enter the ${kind === 'images' ? 'image reference (e.g. nginx:alpine)' : kind.slice(0, -1) + ' name'}.`,
      inputLabel: kind === 'images' ? 'Image reference' : 'Resource name',
      confirmLabel: 'Continue',
      onConfirm: (value) => run(value),
    });
  }

  function action(kind: 'Container' | 'Project', target: string, verb: string) {
    const dangerous = ['stop', 'restart', 'pause', 'rm'].includes(verb);
    setDialog({
      title: `${verb} ${kind.toLowerCase()}`,
      message: `Run "${verb}" on ${kind.toLowerCase()} "${target}" on ${host?.name}? This may interrupt workloads.`,
      confirmLabel: verb,
      danger: dangerous,
      onConfirm: () => {
        void perform(async () => {
          await rpc(kind + 'Action', selected, password, target, verb);
          await refresh();
        });
      },
    });
  }

  function requestDisconnectHost(targetHost: Host) {
    const conn = connections.find((c) => c.hostId === targetHost.id);
    const details = conn
      ? `Active: ${conn.pooledSsh} pooled SSH, ${conn.terminals} terminal(s), ${conn.logStreams} log stream(s), ${conn.tunnels} tunnel(s).`
      : 'Close any pooled SSH connections, terminals, and log streams for this host.';
    setDialog({
      title: `Disconnect ${targetHost.name}`,
      message: `${details}\n\nNote: SSH tunnels will stay open unless stopped on the SSH tunnels tab.`,
      confirmLabel: 'Disconnect host',
      danger: true,
      onConfirm: () => {
        void perform(async () => {
          await rpc('DisconnectHost', targetHost.id, false);
          setLoaded(false);
          setLogs(null);
          setExecTarget('');
          setLogTarget('');
        });
      },
    });
  }

  function requestVerifyHostKey(targetHost: Host) {
    void perform(async () => {
      const info = await rpc<HostKeyInfo>('ProbeHostFingerprint', targetHost.address, targetHost.port);
      setDialog({
        title: `Trust host key for ${targetHost.name}?`,
        message: `No credentials were sent.\n\nServer: ${targetHost.address}:${targetHost.port}\nKey type: ${info.keyType}\nFingerprint: ${info.fingerprint}\n\nConfirm to pin this key. Future connections will refuse any change to this fingerprint.`,
        confirmLabel: 'Trust & pin fingerprint',
        onConfirm: () => {
          void perform(async () => {
            await rpc<Host>('PinHostFingerprint', targetHost.id, info.fingerprint);
            await loadHosts();
          });
        },
      });
    });
  }

  function requestDeleteHost(targetHost: Host) {
    setDialog({
      title: 'Remove saved host',
      message: `Remove "${targetHost.name}" (${targetHost.address})? Active terminals, tunnels, log streams, and pooled connections will be closed, and any saved keyring credential will be deleted.`,
      confirmLabel: 'Remove host',
      danger: true,
      onConfirm: () => {
        void perform(async () => {
          await rpc('DeleteHost', targetHost.id);
          setMountedHosts((prev) => prev.filter((id) => id !== targetHost.id));
          setSecrets((prev) => {
            const copy = { ...prev };
            delete copy[targetHost.id];
            return copy;
          });
          select('');
          await loadHosts();
        });
      },
    });
  }

  return (
    <div className="shell">
      <aside>
        <div className="brand">
          <span>›_</span> Termigo <small>PREVIEW</small>
        </div>
        <div className="sidehead">
          SERVERS{' '}
          <button
            type="button"
            aria-label="Add server"
            className="btn-compact"
            onClick={() => {
              setModalError('');
              setDraft({ ...blank });
            }}
          >
            ＋
          </button>
        </div>
        {hosts.map((h) => {
          const c = connections.find((x) => x.hostId === h.id);
          const count = c ? c.terminals + c.tunnels + c.pooledSsh + c.logStreams : 0;
          return (
            <button
              type="button"
              key={h.id}
              className={'host ' + (selected === h.id ? 'active' : '')}
              onClick={() => select(h.id)}
            >
              <div className="host-meta">
                <b>{h.name}</b>
                {!h.fingerprint ? (
                  <span className="pill warn" title="Host key not yet verified">
                    Unverified
                  </span>
                ) : (
                  count > 0 && (
                    <span className="pill" title="Active sessions/connections">
                      {c?.terminals ? `${c.terminals}T` : ''}
                      {c?.tunnels ? ` ${c.tunnels}F` : ''}
                      {!c?.terminals && !c?.tunnels ? '●' : ''}
                    </span>
                  )
                )}
              </div>
              <small>
                {h.user}@{h.address}:{h.port}
              </small>
            </button>
          );
        })}
        {!hosts.length && <p className="muted">Add your first SSH host.</p>}
        <footer>Local-first · MIT · No telemetry</footer>
      </aside>

      <main>
        <header>
          <div>
            <h1>{host?.name || 'Server workspace'}</h1>
            <p>
              {host
                ? `${host.user}@${host.address}:${host.port} · ${host.auth === 'key' ? 'Private key' : 'Password'} auth`
                : 'Manage your remote infrastructure from one place.'}
            </p>
          </div>
          {host && (
            <div className="actions">
              {activeConn && (activeConn.pooledSsh > 0 || activeConn.terminals > 0 || activeConn.logStreams > 0) && (
                <button type="button" className="danger" onClick={() => requestDisconnectHost(host)}>
                  Disconnect
                </button>
              )}
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setModalError('');
                  setDraft({ ...host });
                }}
              >
                Edit
              </button>
              <button type="button" disabled={busy} onClick={() => requestDeleteHost(host)}>
                Remove
              </button>
            </div>
          )}
        </header>

        <OperationsBar
          hosts={hosts}
          operations={operations}
          transfers={transfers}
          onRefresh={() => void refreshActivity()}
          onError={(msg) => setError(msg)}
        />

        {error && (
          <div role="alert" className="error">
            <span>{error}</span>
            <button type="button" className="btn-compact" onClick={() => setError('')}>
              Dismiss
            </button>
          </div>
        )}

        {!host ? (
          <section className="empty">
            <h2>Connect to your infrastructure</h2>
            <p>SSH terminal, SFTP, port forwarding, and graphical Docker / Compose administration. No remote agent required.</p>
            <button
              type="button"
              className="primary"
              onClick={() => {
                setModalError('');
                setDraft({ ...blank });
              }}
            >
              Add server
            </button>
          </section>
        ) : (
          <>
            {!pinned && (
              <section className="warning" role="alert">
                <div className="actions">
                  <span>
                    Host key not verified yet. Verify and pin this server&apos;s fingerprint before connecting (no password or key is sent during verification).
                  </span>
                  <button
                    type="button"
                    className="primary btn-compact"
                    disabled={busy}
                    onClick={() => requestVerifyHostKey(host)}
                  >
                    Verify host key
                  </button>
                </div>
              </section>
            )}

            <section className="connect">
              <label>
                {host.auth === 'key' ? 'Key passphrase (optional)' : 'SSH password'}
                <input
                  type="password"
                  autoComplete="off"
                  value={password}
                  onChange={(e) => setPasswordFor(selected, e.target.value)}
                />
              </label>
              <button
                type="button"
                className="primary"
                disabled={busy || !ready || dedicated(tab)}
                onClick={() => void perform(() => refresh())}
              >
                {busy ? 'Working…' : 'Load Docker'}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setPasswordFor(selected, '');
                  setContainers([]);
                  setProjects([]);
                  setLoaded(false);
                  setLogs(null);
                }}
              >
                Clear secret
              </button>
              <button
                type="button"
                disabled={busy || !password || !vaultInfo.available}
                onClick={() =>
                  setDialog({
                    title: 'Save credential to OS keyring',
                    message: `Store this credential in ${vaultInfo.backend} for "${host.name}"? It is bound to the exact host identity and never written to SQLite.`,
                    confirmLabel: 'Save to vault',
                    onConfirm: () => {
                      void perform(async () => {
                        await rpc('StoreCredential', selected, password);
                        setSavedInVault((prev) => ({ ...prev, [selected]: true }));
                      });
                    },
                  })
                }
              >
                Save to vault
              </button>
              <button
                type="button"
                disabled={busy || !vaultInfo.available}
                onClick={() =>
                  void perform(async () => {
                    const saved = await rpc<string>('LoadCredential', selected);
                    setPasswordFor(selected, saved);
                    setSavedInVault((prev) => ({ ...prev, [selected]: true }));
                  })
                }
              >
                Load saved{savedInVault[selected] ? ' ●' : ''}
              </button>
              <button
                type="button"
                disabled={busy || !vaultInfo.available}
                onClick={() =>
                  setDialog({
                    title: 'Forget saved credential',
                    message: `Delete the saved credential for "${host.name}" from ${vaultInfo.backend}?`,
                    confirmLabel: 'Forget',
                    danger: true,
                    onConfirm: () => {
                      void perform(async () => {
                        await rpc('ForgetCredential', selected);
                        setPasswordFor(selected, '');
                        setSavedInVault((prev) => ({ ...prev, [selected]: false }));
                        setLoaded(false);
                        setLogs(null);
                      });
                    },
                  })
                }
              >
                Forget saved
              </button>
              <small className="connect-note">
                Credentials stay in memory unless explicitly saved to the OS keyring.{' '}
                {vaultInfo.message}
              </small>
            </section>

            <nav role="tablist" aria-label="Workspace sections">
              {(Object.keys(tabs) as Tab[]).map((t) => (
                <button
                  type="button"
                  role="tab"
                  aria-selected={tab === t}
                  key={t}
                  className={tab === t ? 'active' : ''}
                  onClick={() => {
                    setTab(t);
                    setSearch('');
                    setProjectFilter('');
                    setExecTarget('');
                    if (t !== 'stats') setStatsAutoPoll(false);
                    if (t === 'stack') setStackProject('');
                    setLoaded(false);
                    setLogs(null);
                    setLogTarget('');
                    if (ready && !dedicated(t)) void perform(() => refresh(t, ''));
                  }}
                >
                  {tabs[t]}
                </button>
              ))}
              <button
                type="button"
                disabled={busy || !ready || dedicated(tab)}
                onClick={() => void perform(() => refresh())}
              >
                Refresh
              </button>
            </nav>

            {!dedicated(tab) && loaded && (
              <div className="actions search-row">
                <input
                  aria-label="Filter resources"
                  placeholder="Filter resources…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </div>
            )}

            {/* Preserved per-host workspaces: terminals, files, and Compose stay mounted across switches */}
            {mountedHosts.map((hid) => {
              const hObj = hosts.find((x) => x.id === hid);
              if (!hObj) return null;
              const hSecret = secrets[hid] ?? '';
              const hReady = !!hObj.fingerprint && (hObj.auth === 'key' || !!hSecret);
              const isSelected = hid === selected;
              return (
                <React.Fragment key={hid}>
                  <TerminalWorkspace
                    host={hid}
                    password={hSecret}
                    ready={hReady}
                    visible={isSelected && tab === 'terminal'}
                  />
                  <div hidden={!(isSelected && tab === 'files')}>
                    <FilesPane
                      host={hid}
                      secret={hSecret}
                      ready={hReady}
                      onDialog={setDialog}
                      onActivity={() => void refreshActivity()}
                    />
                  </div>
                  <div hidden={!(isSelected && tab === 'stack')}>
                    <ComposePane
                      host={hid}
                      secret={hSecret}
                      ready={hReady}
                      project={isSelected ? stackProject : ''}
                      onDialog={setDialog}
                      onActivity={() => void refreshActivity()}
                    />
                  </div>
                  <div hidden={!(isSelected && tab === 'overview')}>
                    <OverviewPane host={hid} secret={hSecret} ready={hReady} />
                  </div>
                  <div hidden={!(isSelected && tab === 'tunnels')}>
                    <TunnelsPane
                      host={hid}
                      secret={hSecret}
                      ready={hReady}
                      onChanged={() => void refreshActivity()}
                    />
                  </div>
                </React.Fragment>
              );
            })}

            {!dedicated(tab) && (
              !loaded ? (
                <section className="empty">Load Docker to view remote resources.</section>
              ) : tab === 'containers' ? (
                <section className="table">
                  {projectFilter && (
                    <div className="actions">
                      <b>Compose project: {projectFilter}</b>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => {
                          setProjectFilter('');
                          void perform(() => refresh('containers', ''));
                        }}
                      >
                        All containers
                      </button>
                    </div>
                  )}
                  <table>
                    <thead>
                      <tr>
                        <th>Container</th>
                        <th>Image</th>
                        <th>Status</th>
                        <th>Ports</th>
                        <th>Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {containers
                        .filter((c) =>
                          [c.Names, c.Image, c.Status, c.Ports]
                            .join(' ')
                            .toLowerCase()
                            .includes(search.toLowerCase()),
                        )
                        .map((c) => (
                          <tr key={c.ID}>
                            <td>{c.Names}</td>
                            <td>{c.Image}</td>
                            <td>
                              <span className={c.State === 'running' ? 'running' : ''}>{c.Status}</span>
                            </td>
                            <td>{c.Ports}</td>
                            <td className="actions">
                              {['start', 'stop', 'restart', 'pause', 'unpause', 'rm'].map((v) => (
                                <button
                                  type="button"
                                  className="btn-compact"
                                  key={v}
                                  disabled={busy || !ready}
                                  onClick={() => action('Container', c.ID, v)}
                                >
                                  {v}
                                </button>
                              ))}
                              <button
                                type="button"
                                className="btn-compact"
                                disabled={busy || !ready}
                                onClick={() => {
                                  setLogs(null);
                                  setLogTarget(c.ID);
                                }}
                              >
                                Logs
                              </button>
                              <button
                                type="button"
                                className="btn-compact"
                                disabled={busy || !ready}
                                onClick={() =>
                                  void perform(async () =>
                                    setLogs(await rpc<string>('ContainerDetails', selected, password, c.ID)),
                                  )
                                }
                              >
                                Inspect
                              </button>
                              <button
                                type="button"
                                className="btn-compact"
                                disabled={busy || !ready || c.State !== 'running'}
                                onClick={() => setExecTarget(c.ID)}
                              >
                                Exec
                              </button>
                            </td>
                          </tr>
                        ))}
                    </tbody>
                  </table>
                  {!containers.length && <p className="muted">No containers.</p>}
                </section>
              ) : tab === 'compose' ? (
                <section className="table">
                  <table>
                    <thead>
                      <tr>
                        <th>Project</th>
                        <th>Status</th>
                        <th>Compose files</th>
                        <th>Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {projects
                        .filter((p) =>
                          [p.Name, p.Status, p.ConfigFiles]
                            .join(' ')
                            .toLowerCase()
                            .includes(search.toLowerCase()),
                        )
                        .map((p) => (
                          <tr key={p.Name}>
                            <td>{p.Name}</td>
                            <td>{p.Status}</td>
                            <td>{p.ConfigFiles}</td>
                            <td className="actions">
                              {['start', 'stop', 'restart'].map((v) => (
                                <button
                                  type="button"
                                  className="btn-compact"
                                  key={v}
                                  disabled={busy || !ready}
                                  onClick={() => action('Project', p.Name, v)}
                                >
                                  {v}
                                </button>
                              ))}
                              <button
                                type="button"
                                className="btn-compact"
                                disabled={busy || !ready}
                                onClick={() => {
                                  setTab('containers');
                                  setProjectFilter(p.Name);
                                  setLogs(null);
                                  setLogTarget('');
                                  void perform(() => refresh('containers', p.Name));
                                }}
                              >
                                Services
                              </button>
                              <button
                                type="button"
                                className="btn-compact primary"
                                disabled={busy || !ready}
                                onClick={() => {
                                  setStackProject(p.Name);
                                  setTab('stack');
                                  setLogs(null);
                                }}
                              >
                                Manage stack
                              </button>
                            </td>
                          </tr>
                        ))}
                    </tbody>
                  </table>
                  {!projects.length && <p className="muted">No Compose projects.</p>}
                </section>
              ) : (
                <section className="table">
                  {tab === 'stats' && (
                    <StatsChart
                      history={statsHistory}
                      autoPoll={statsAutoPoll}
                      onToggleAutoPoll={() => setStatsAutoPoll((v) => !v)}
                    />
                  )}
                  {tab !== 'stats' && (
                    <div className="actions">
                      <button
                        type="button"
                        className="primary"
                        disabled={busy || !ready}
                        onClick={() => resourceAction(tab, tab === 'images' ? 'pull' : 'create')}
                      >
                        {tab === 'images' ? 'Pull image' : 'Create ' + tab.slice(0, -1)}
                      </button>
                    </div>
                  )}
                  <table>
                    <thead>
                      <tr>
                        {resources.columns.map((c) => (
                          <th key={c}>{c}</th>
                        ))}
                        {tab !== 'stats' && <th>Actions</th>}
                      </tr>
                    </thead>
                    <tbody>
                      {resources.rows
                        .filter((r) => r.join(' ').toLowerCase().includes(search.toLowerCase()))
                        .map((r, i) => (
                          <tr key={i}>
                            {r.map((v, j) => (
                              <td key={j}>{v}</td>
                            ))}
                            {tab !== 'stats' && (
                              <td>
                                <div className="actions">
                                  {tab === 'volumes' && (
                                    <button
                                      type="button"
                                      className="btn-compact"
                                      disabled={busy}
                                      onClick={() => {
                                        setBackupVol(r[0]);
                                        setBackupPath(`/tmp/${r[0]}-backup.tar.gz`);
                                      }}
                                    >
                                      Backup / restore
                                    </button>
                                  )}
                                  <button
                                    type="button"
                                    className="btn-compact danger"
                                    disabled={busy || !ready}
                                    onClick={() => resourceAction(tab, 'remove', tab === 'images' ? r[2] : r[0])}
                                  >
                                    Remove
                                  </button>
                                </div>
                              </td>
                            )}
                          </tr>
                        ))}
                    </tbody>
                  </table>
                  {!resources.rows.length && <p className="muted">No resources.</p>}

                  {tab === 'images' && (
                    <div className="sub-panel">
                      <h3>Docker registry authentication</h3>
                      <p className="muted">
                        Passwords/tokens are sent via <code>--password-stdin</code> and never passed on the command line or stored by Termigo. Docker itself may persist credentials in the server&apos;s Docker config.
                      </p>
                      <div className="transfer">
                        <label>
                          Registry (blank = Docker Hub)
                          <input value={regHost} placeholder="ghcr.io" onChange={(e) => setRegHost(e.target.value)} />
                        </label>
                        <label>
                          Username
                          <input value={regUser} onChange={(e) => setRegUser(e.target.value)} />
                        </label>
                        <label className="wide">
                          Password or access token
                          <input
                            type="password"
                            autoComplete="off"
                            value={regPass}
                            onChange={(e) => setRegPass(e.target.value)}
                          />
                        </label>
                        <div className="actions">
                          <button
                            type="button"
                            className="primary"
                            disabled={busy || !ready || !regUser || !regPass}
                            onClick={() => {
                              const token = regPass;
                              setRegPass('');
                              void perform(async () => {
                                const out = await rpc<string>('DockerLogin', selected, password, regHost, regUser, token);
                                setLogs(out || 'Login succeeded');
                              });
                            }}
                          >
                            Sign in
                          </button>
                          <button
                            type="button"
                            disabled={busy || !ready}
                            onClick={() =>
                              setDialog({
                                title: 'Docker registry sign out',
                                message: `Run docker logout${regHost ? ' ' + regHost : ''} on ${host.name}?`,
                                confirmLabel: 'Sign out',
                                onConfirm: () => {
                                  void perform(async () => {
                                    const out = await rpc<string>('DockerLogout', selected, password, regHost);
                                    setLogs(out || 'Logged out');
                                  });
                                },
                              })
                            }
                          >
                            Sign out
                          </button>
                        </div>
                      </div>
                    </div>
                  )}

                  {tab === 'volumes' && (
                    <div className="sub-panel">
                      <h3>Volume backup &amp; restore</h3>
                      <p className="muted">
                        Uses a helper image that must already exist locally on the server (no implicit pulls). Backups never overwrite existing archives. Stop containers using the volume before restoring.
                      </p>
                      <div className="transfer">
                        <label>
                          Volume name
                          <input value={backupVol} placeholder="pgdata" onChange={(e) => setBackupVol(e.target.value)} />
                        </label>
                        <label>
                          Local helper image (must have tar)
                          <input value={helperImage} placeholder="alpine:3.21" onChange={(e) => setHelperImage(e.target.value)} />
                        </label>
                        <label className="wide">
                          Remote archive path (.tar.gz)
                          <input value={backupPath} onChange={(e) => setBackupPath(e.target.value)} />
                        </label>
                        <div className="actions">
                          <button
                            type="button"
                            className="primary"
                            disabled={busy || !ready || !backupVol || !backupPath || !helperImage}
                            onClick={() =>
                              setDialog({
                                title: 'Backup Docker volume',
                                message: `Create archive ${backupPath} from volume "${backupVol}" (read-only mount) using local image ${helperImage}? File will be chmod 0600.`,
                                confirmLabel: 'Create backup',
                                onConfirm: () => {
                                  void perform(async () => {
                                    const out = await rpc<string>('BackupVolume', selected, password, backupVol, backupPath, helperImage);
                                    setLogs(out || 'Backup completed');
                                  });
                                },
                              })
                            }
                          >
                            Backup volume
                          </button>
                          <button
                            type="button"
                            className="danger"
                            disabled={busy || !ready || !backupVol || !backupPath || !helperImage}
                            onClick={() =>
                              setDialog({
                                title: 'Restore Docker volume',
                                message: `Extract ${backupPath} into volume "${backupVol}"? Existing files in the volume may be overwritten. Stop dependent containers first.`,
                                confirmLabel: 'Restore volume',
                                danger: true,
                                requireMatchText: backupVol,
                                onConfirm: (typed) => {
                                  void perform(async () => {
                                    const out = await rpc<string>('RestoreVolume', selected, password, backupVol, typed, backupPath, helperImage);
                                    setLogs(out || 'Restore completed');
                                  });
                                },
                              })
                            }
                          >
                            Restore volume
                          </button>
                        </div>
                      </div>
                    </div>
                  )}
                </section>
              )
            )}

            {execTarget && (
              <section className="table">
                <div className="actions">
                  <b>Container shell</b>
                  <select
                    aria-label="Container shell binary"
                    value={execShell}
                    onChange={(e) => setExecShell(e.target.value as 'sh' | 'bash')}
                  >
                    <option value="sh">sh</option>
                    <option value="bash">bash</option>
                  </select>
                  <button type="button" onClick={() => setExecTarget('')}>
                    Close shell
                  </button>
                </div>
                <TerminalPane
                  key={selected + execTarget + execShell}
                  host={selected}
                  password={password}
                  ready={ready}
                  visible={true}
                  container={execTarget}
                  shell={execShell}
                />
              </section>
            )}

            {logTarget && (
              <LogsPane
                key={selected + ':' + logTarget}
                host={selected}
                secret={password}
                container={logTarget}
                onClose={() => setLogTarget('')}
              />
            )}

            {logs !== null && (
              <section className="log">
                <div className="actions">
                  <b>Output</b>
                  <button type="button" onClick={() => setLogs(null)}>
                    Close output
                  </button>
                </div>
                <pre>{logs}</pre>
              </section>
            )}
          </>
        )}
      </main>

      {draft && (
        <div
          className="overlay"
          role="presentation"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) {
              setDraft(null);
              setModalError('');
            }
          }}
        >
          <form
            role="dialog"
            aria-modal="true"
            aria-labelledby="host-modal-title"
            onSubmit={(e) => {
              e.preventDefault();
              setModalError('');
              setBusy(true);
              void rpc<Host>('SaveHost', draft)
                .then(async (saved) => {
                  await loadHosts();
                  select(saved.id);
                  setDraft(null);
                })
                .catch((err) => setModalError(String(err)))
                .finally(() => {
                  setBusy(false);
                  void refreshActivity();
                });
            }}
          >
            <h2 id="host-modal-title">{draft.id ? 'Edit' : 'Add'} server</h2>
            {(['name', 'address', 'user'] as const).map((k) => (
              <label key={k}>
                {k[0].toUpperCase() + k.slice(1)}
                <input
                  required
                  value={draft[k]}
                  onChange={(e) => setDraft({ ...draft, [k]: e.target.value })}
                />
              </label>
            ))}
            <label>
              Port
              <input
                required
                type="number"
                min={1}
                max={65535}
                value={draft.port}
                onChange={(e) => setDraft({ ...draft, port: Number(e.target.value) })}
              />
            </label>
            <label>
              SHA256 fingerprint (optional)
              <div className="input-with-btn">
                <input
                  value={draft.fingerprint}
                  placeholder="Leave blank to verify on first connect"
                  onChange={(e) => setDraft({ ...draft, fingerprint: e.target.value })}
                />
                <button
                  type="button"
                  className="btn-compact"
                  disabled={busy || !draft.address.trim() || draft.port < 1 || draft.port > 65535}
                  onClick={() => {
                    setModalError('');
                    setBusy(true);
                    void rpc<HostKeyInfo>('ProbeHostFingerprint', draft.address, draft.port)
                      .then((info) => {
                        setDraft((prev) => (prev ? { ...prev, fingerprint: info.fingerprint } : prev));
                      })
                      .catch((err) => setModalError(String(err)))
                      .finally(() => setBusy(false));
                  }}
                >
                  Fetch
                </button>
              </div>
            </label>
            <label>
              Authentication
              <select
                value={draft.auth}
                onChange={(e) => setDraft({ ...draft, auth: e.target.value as Host['auth'] })}
              >
                <option value="password">Password</option>
                <option value="key">Private key file</option>
              </select>
            </label>
            {draft.auth === 'key' && (
              <label>
                Absolute private key path
                <input
                  required
                  value={draft.keyPath}
                  onChange={(e) => setDraft({ ...draft, keyPath: e.target.value })}
                />
              </label>
            )}
            <p className="muted">
              Leave the fingerprint blank to save now and confirm it before your first connection (no credentials are sent during verification). For highest assurance, verify independently (e.g. <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code>).
            </p>
            {modalError && (
              <p role="alert" className="error">
                {modalError}
              </p>
            )}
            <div className="actions dialog-actions">
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setDraft(null);
                  setModalError('');
                }}
              >
                Cancel
              </button>
              <button type="submit" className="primary" disabled={busy}>
                Save
              </button>
            </div>
          </form>
        </div>
      )}

      <ConfirmDialog request={dialog} onClose={() => setDialog(null)} />
    </div>
  );
}

createRoot(document.getElementById('root')!).render(<App />);
