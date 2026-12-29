import { useEffect, useState } from 'react';
import { rpc } from './rpc';
import { StackDesigner } from './StackDesigner';
import type { ComposeSpec, DialogRequest, RemoteDocument } from './types';

const initialYaml =
  'services:\n  web:\n    image: nginx:alpine\n    ports:\n      - "127.0.0.1:8080:80"\n';
const initialEnv = '# Created with mode 0600\n# KEY=value\n';

function isEnvPath(p: string): boolean {
  const base = (p.split('/').pop() ?? '').toLowerCase();
  return base === '.env' || base.startsWith('.env.') || base.endsWith('.env');
}

export function ComposePane({
  host,
  secret,
  ready,
  project,
  onDialog,
  onActivity,
}: {
  host: string;
  secret: string;
  ready: boolean;
  project: string;
  onDialog: (req: DialogRequest) => void;
  onActivity: () => void;
}) {
  const [name, setName] = useState(project);
  const [dir, setDir] = useState('');
  const [paths, setPaths] = useState('');
  const [file, setFile] = useState('');
  const [doc, setDoc] = useState<RemoteDocument | null>(null);
  const [ackUnverified, setAckUnverified] = useState(false);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState('');
  const [error, setError] = useState('');

  useEffect(() => {
    if (project) setName(project);
  }, [project]);

  const spec = (): ComposeSpec => ({
    name,
    directory: dir,
    files: paths
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean),
  });

  async function act(fn: () => Promise<void>) {
    setBusy(true);
    setError('');
    setStatus('');
    try {
      await fn();
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
      onActivity();
    }
  }

  function operate(op: string) {
    const run = () => {
      onActivity();
      void act(async () =>
        setStatus((await rpc<string>('ComposeOperation', host, secret, spec(), op)) || 'Completed: ' + op),
      );
    };
    if (['pull', 'build', 'deploy', 'recreate'].includes(op)) {
      onDialog({
        title: `Run Compose ${op}`,
        message: `Run "docker compose ${op}" for project "${name}" on this server? This can pull images, rebuild, or change running workloads.`,
        confirmLabel: `Run ${op}`,
        danger: op === 'deploy' || op === 'recreate',
        onConfirm: run,
      });
      return;
    }
    run();
  }

  function newDraft(content: string) {
    const apply = () => {
      setDoc({
        text: content,
        revision: '',
        metadata: {
          editable: true,
          editBlockedReason: '',
          metadataVerified: true,
          hardLinks: 1,
          uid: 0,
          gid: 0,
          mode: '0600',
          hasAcl: false,
          hasXattr: false,
          immutable: false,
          warnings: [],
        },
      });
      setAckUnverified(false);
    };
    if (doc) {
      onDialog({
        title: 'Replace unsaved draft?',
        message: 'Discard the current editor contents and start a new file draft?',
        confirmLabel: 'Replace draft',
        danger: true,
        onConfirm: apply,
      });
      return;
    }
    apply();
  }

  const envMode = isEnvPath(file);
  const canSave =
    !!doc && doc.metadata.editable && (doc.revision === '' || doc.metadata.metadataVerified || ackUnverified);

  return (
    <section className="table">
      <h2>Compose workspace</h2>
      <p className="muted">
        Use an existing project or enter its remote directory and ordered Compose files. Requires Docker Compose v2 on the server. Long operations appear in the Activity bar and support cancellation.
      </p>
      {project && (
        <div className="actions">
          <button
            type="button"
            disabled={busy || !ready}
            onClick={() =>
              void act(async () => {
                const r = await rpc<ComposeSpec>('DiscoveredComposeSpec', host, secret, project);
                setName(r.name);
                setDir(r.directory);
                setPaths(r.files.join('\n'));
                setFile(r.files[0] ?? '');
                setDoc(null);
              })
            }
          >
            Load discovered paths for {project}
          </button>
        </div>
      )}
      <div className="transfer">
        <label>
          Project name
          <input disabled={busy} value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>
          Remote project directory
          <input disabled={busy} value={dir} placeholder="/opt/myapp" onChange={(e) => setDir(e.target.value)} />
        </label>
        <label className="wide">
          Absolute Compose file paths (one per line)
          <textarea disabled={busy} rows={3} value={paths} onChange={(e) => setPaths(e.target.value)} />
        </label>
      </div>
      <div className="actions">
        {['validate', 'services', 'pull', 'build', 'deploy', 'recreate', 'logs'].map((op) => (
          <button
            type="button"
            key={op}
            className={op === 'deploy' ? 'primary' : ''}
            disabled={busy || !ready || !name || !dir || !paths}
            onClick={() => operate(op)}
          >
            {op}
          </button>
        ))}
      </div>

      <h3>Remote YAML / environment file editor</h3>
      <p className="muted">
        New YAML and <code>.env</code> files are created exclusively with mode <code>0600</code> (never overwriting). Environment files are validated for <code>KEY=value</code> format without logging values.
      </p>
      <div className="actions">
        <input
          disabled={busy}
          aria-label="Remote file path"
          placeholder="/opt/myapp/compose.yml or /opt/myapp/.env"
          value={file}
          onChange={(e) => {
            setFile(e.target.value);
            setDoc(null);
          }}
        />
        <button
          type="button"
          disabled={busy || !ready || !file}
          onClick={() =>
            void act(async () => {
              setDoc(await rpc<RemoteDocument>('ReadRemoteFile', host, secret, file));
              setAckUnverified(false);
            })
          }
        >
          Read file
        </button>
        <button type="button" disabled={busy || !ready || !file} onClick={() => newDraft(initialYaml)}>
          New YAML
        </button>
        <button type="button" disabled={busy || !ready || !file} onClick={() => newDraft(initialEnv)}>
          New .env
        </button>
      </div>

      <StackDesigner
        disabled={busy || !file || envMode}
        currentYaml={doc && !envMode ? doc.text : undefined}
        onGenerate={(yaml) => {
          const apply = () => {
            setDoc((prev) =>
              prev
                ? { ...prev, text: yaml }
                : {
                    text: yaml,
                    revision: '',
                    metadata: {
                      editable: true,
                      editBlockedReason: '',
                      metadataVerified: true,
                      hardLinks: 1,
                      uid: 0,
                      gid: 0,
                      mode: '0600',
                      hasAcl: false,
                      hasXattr: false,
                      immutable: false,
                      warnings: [],
                    },
                  },
            );
          };
          if (doc && doc.text !== yaml) {
            onDialog({
              title: 'Apply visual Compose changes?',
              message: 'Replace the editor YAML contents with the output from the visual designer? (Comments will be removed.)',
              confirmLabel: 'Apply changes',
              onConfirm: apply,
            });
            return;
          }
          apply();
        }}
      />

      {doc && (
        <div className="file-editor">
          {!doc.metadata.editable && (
            <p className="warning" role="alert">
              Read-only: {doc.metadata.editBlockedReason}
            </p>
          )}
          {doc.metadata.warnings.length > 0 && (
            <div className="warning">
              {doc.metadata.warnings.map((w, i) => (
                <div key={i}>{w}</div>
              ))}
            </div>
          )}
          {doc.revision !== '' && doc.metadata.editable && !doc.metadata.metadataVerified && (
            <label className="inline-check">
              <input
                type="checkbox"
                checked={ackUnverified}
                onChange={(e) => setAckUnverified(e.target.checked)}
              />
              I understand the server lacked tools to fully verify ACLs/xattrs before atomic replacement.
            </label>
          )}
          {envMode && (
            <p className="warning">
              Environment file mode: avoid committing or sharing secrets. Saved with mode 0600 when newly created.
            </p>
          )}
          <textarea
            disabled={busy}
            readOnly={!doc.metadata.editable}
            spellCheck={false}
            value={doc.text}
            onChange={(e) => setDoc({ ...doc, text: e.target.value })}
          />
          <div className="actions">
            <button
              type="button"
              className="primary"
              disabled={busy || !ready || !canSave}
              onClick={() =>
                onDialog({
                  title: doc.revision ? 'Save remote file' : 'Create remote file',
                  message: `${doc.revision ? 'Atomically replace' : 'Create'} ${file} on the remote server?`,
                  confirmLabel: 'Save file',
                  danger: true,
                  onConfirm: () => {
                    void act(async () => {
                      let revision: string;
                      if (doc.revision) {
                        revision = await rpc<string>('SaveRemoteFile', host, secret, file, doc.revision, doc.text);
                      } else if (envMode) {
                        revision = await rpc<string>('CreateEnvFile', host, secret, file, doc.text);
                      } else {
                        revision = await rpc<string>('CreateComposeFile', host, secret, file, doc.text);
                      }
                      setDoc({ ...doc, revision });
                      setStatus(envMode ? 'Environment file saved.' : 'Saved. Run validate before deploying.');
                    });
                  },
                })
              }
            >
              Save file
            </button>
          </div>
        </div>
      )}

      {busy && (
        <p role="status">
          Operation running. You can cancel long operations from the Activity bar above; server-side Docker daemon jobs may continue.
        </p>
      )}
      {error && (
        <div role="alert" className="error">
          <span>{error}</span>
          <button type="button" className="btn-compact" onClick={() => setError('')}>
            Dismiss
          </button>
        </div>
      )}
      {status && <pre className="output">{status}</pre>}
    </section>
  );
}
