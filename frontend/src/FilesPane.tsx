import { useState } from 'react';
import { rpc } from './rpc';
import type { DialogRequest, FileEntry, RemoteDocument, RemoteListing } from './types';

function fileBaseName(p: string): string {
  const parts = p.split('/').filter(Boolean);
  return parts[parts.length - 1] ?? '';
}

function parentDir(p: string): string {
  const clean = p.replace(/\/+$/, '');
  const idx = clean.lastIndexOf('/');
  return idx <= 0 ? '/' : clean.slice(0, idx);
}

export function FilesPane({
  host,
  secret,
  ready,
  onDialog,
  onActivity,
}: {
  host: string;
  secret: string;
  ready: boolean;
  onDialog: (req: DialogRequest) => void;
  onActivity: () => void;
}) {
  const [listing, setListing] = useState<RemoteListing | null>(null);
  const [dir, setDir] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const [editor, setEditor] = useState<(RemoteDocument & { path: string }) | null>(null);
  const [ackUnverified, setAckUnverified] = useState(false);
  const [local, setLocal] = useState('');
  const [remote, setRemote] = useState('');

  async function act(fn: () => Promise<void>) {
    setBusy(true);
    setError('');
    setMessage('');
    try {
      await fn();
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function open(path: string) {
    const r = await rpc<RemoteListing>('ListFiles', host, secret, path);
    setListing(r);
    setDir(r.path);
  }

  async function pickUpload() {
    try {
      const chosen = await rpc<string>('PickLocalFile', 'Select local file to upload');
      if (chosen) {
        setLocal(chosen);
        if (listing && !remote) {
          const base = chosen.split(/[\\/]/).pop() ?? '';
          if (base) setRemote((listing.path === '/' ? '' : listing.path) + '/' + base);
        }
      }
    } catch (e) {
      setError(String(e));
    }
  }

  async function pickDownload() {
    try {
      const chosen = await rpc<string>(
        'PickSaveFile',
        'Choose local destination (must not exist)',
        fileBaseName(remote),
      );
      if (chosen) setLocal(chosen);
    } catch (e) {
      setError(String(e));
    }
  }

  function requestNewDir() {
    const base = listing?.path ? (listing.path === '/' ? '/' : listing.path + '/') : '/';
    onDialog({
      title: 'Create remote directory',
      message: 'Enter an absolute path for the new directory on the remote server.',
      inputLabel: 'Remote directory path',
      initialValue: base,
      confirmLabel: 'Create directory',
      onConfirm: (name) => {
        void act(async () => {
          await rpc('MakeRemoteDirectory', host, secret, name);
          setMessage('Created directory ' + name);
          if (listing) await open(listing.path).catch(() => {});
        });
      },
    });
  }

  function requestRename(f: FileEntry) {
    const suggestion = parentDir(f.path) === '/' ? '/' + f.name : parentDir(f.path) + '/' + f.name;
    onDialog({
      title: 'Rename remote item',
      message: 'Non-destructive rename: fails if the destination path already exists.',
      inputLabel: 'New absolute path',
      initialValue: suggestion,
      confirmLabel: 'Rename',
      onConfirm: (nextPath) => {
        void act(async () => {
          await rpc('RenameRemoteFile', host, secret, f.path, nextPath);
          setMessage(`Renamed to ${nextPath}`);
          if (listing) await open(listing.path).catch(() => {});
        });
      },
    });
  }

  const canSaveEditor =
    !!editor &&
    editor.metadata.editable &&
    (editor.metadata.metadataVerified || ackUnverified);

  return (
    <section className="table">
      <h2>SFTP files</h2>
      <div className="actions">
        <input
          aria-label="Remote directory"
          value={dir}
          placeholder="Remote home directory"
          onChange={(e) => setDir(e.target.value)}
        />
        <button type="button" className="primary" disabled={busy || !ready} onClick={() => void act(() => open(dir))}>
          Open directory
        </button>
        <button
          type="button"
          disabled={busy || !ready || !listing}
          onClick={() => void act(() => open(parentDir(listing!.path)))}
        >
          Up
        </button>
        <button type="button" disabled={busy || !ready} onClick={requestNewDir}>
          New directory
        </button>
      </div>

      {error && (
        <div role="alert" className="error">
          <span>{error}</span>
          <button type="button" className="btn-compact" onClick={() => setError('')}>
            Dismiss
          </button>
        </div>
      )}
      {message && (
        <p role="status" className="status-note">
          {message}
        </p>
      )}
      {busy && <p role="status">Working…</p>}

      {listing && (
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Bytes</th>
              <th>Permissions</th>
              <th>Modified</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {listing.files.map((f) => (
              <tr key={f.path}>
                <td>
                  {f.directory ? (
                    <button type="button" className="btn-compact" disabled={busy} onClick={() => void act(() => open(f.path))}>
                      ▸ {f.name}
                    </button>
                  ) : (
                    f.name
                  )}
                  {f.link ? ' ↗' : ''}
                </td>
                <td>{f.directory ? '—' : f.size}</td>
                <td>
                  <code>{f.mode}</code>
                </td>
                <td>{f.modified}</td>
                <td>
                  <div className="actions">
                    {!f.directory && !f.link && (
                      <>
                        <button type="button" className="btn-compact" disabled={busy} onClick={() => setRemote(f.path)}>
                          Select
                        </button>
                        <button
                          type="button"
                          className="btn-compact"
                          disabled={busy || f.size > 1048576}
                          onClick={() =>
                            void act(async () => {
                              const doc = await rpc<RemoteDocument>('ReadRemoteFile', host, secret, f.path);
                              setEditor({ ...doc, path: f.path });
                              setAckUnverified(false);
                            })
                          }
                        >
                          Edit
                        </button>
                      </>
                    )}
                    {!f.link && (
                      <button type="button" className="btn-compact" disabled={busy} onClick={() => requestRename(f)}>
                        Rename
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <h3>Transfer files</h3>
      <p className="muted">
        Queued transfers show progress and cancellation in the Activity bar above across all tabs. Existing destination files are never overwritten. Uploads are created with mode <code>0600</code>. Max 2 GiB per transfer.
      </p>
      <div className="transfer">
        <label>
          Local file path
          <div className="input-with-btn">
            <input value={local} placeholder="/path/to/local/file" onChange={(e) => setLocal(e.target.value)} />
            <button type="button" className="btn-compact" onClick={() => void pickUpload()}>
              Browse…
            </button>
            <button type="button" className="btn-compact" onClick={() => void pickDownload()}>
              Save as…
            </button>
          </div>
        </label>
        <label>
          Remote file path
          <input value={remote} placeholder="/path/to/remote/file" onChange={(e) => setRemote(e.target.value)} />
        </label>
        <div className="actions">
          <button
            type="button"
            className="primary"
            disabled={busy || !ready || !local || !remote}
            onClick={() =>
              onDialog({
                title: 'Queue file upload',
                message: `Upload local file:\n${local}\n\nTo remote path:\n${remote}\n\nDestination must not already exist and will be created with mode 0600.`,
                confirmLabel: 'Queue upload',
                onConfirm: () => {
                  void act(async () => {
                    await rpc('StartUpload', host, secret, local, remote);
                    setMessage('Upload queued — track progress or cancel in the Activity bar.');
                    onActivity();
                  });
                },
              })
            }
          >
            Upload (queued)
          </button>
          <button
            type="button"
            disabled={busy || !ready || !local || !remote}
            onClick={() =>
              onDialog({
                title: 'Queue file download',
                message: `Download remote file:\n${remote}\n\nTo local path:\n${local}\n\nDestination must not already exist and will be created with mode 0600.`,
                confirmLabel: 'Queue download',
                onConfirm: () => {
                  void act(async () => {
                    await rpc('StartDownload', host, secret, remote, local);
                    setMessage('Download queued — track progress or cancel in the Activity bar.');
                    onActivity();
                  });
                },
              })
            }
          >
            Download (queued)
          </button>
        </div>
      </div>

      {editor && (
        <div className="file-editor">
          <h3>{editor.path}</h3>
          <p className="muted">
            Mode <code>{editor.metadata.mode}</code> · UID:GID <code>{editor.metadata.uid}:{editor.metadata.gid}</code> · Links <code>{editor.metadata.hardLinks}</code> · UTF-8 only (max 1 MiB).
          </p>
          {!editor.metadata.editable && (
            <p className="warning" role="alert">
              Read-only: {editor.metadata.editBlockedReason || 'Editing is disabled to protect remote file metadata.'}
            </p>
          )}
          {editor.metadata.warnings.length > 0 && (
            <div className="warning">
              {editor.metadata.warnings.map((w, i) => (
                <div key={i}>{w}</div>
              ))}
            </div>
          )}
          {editor.metadata.editable && !editor.metadata.metadataVerified && (
            <label className="inline-check">
              <input
                type="checkbox"
                checked={ackUnverified}
                onChange={(e) => setAckUnverified(e.target.checked)}
              />
              I understand the server lacked tools to fully verify ACLs/xattrs before atomic replacement.
            </label>
          )}
          <textarea
            spellCheck={false}
            readOnly={!editor.metadata.editable}
            value={editor.text}
            onChange={(e) => setEditor({ ...editor, text: e.target.value })}
          />
          <div className="actions">
            <button type="button" disabled={busy} onClick={() => setEditor(null)}>
              Close
            </button>
            <button
              type="button"
              className="primary"
              disabled={busy || !ready || !canSaveEditor}
              onClick={() =>
                onDialog({
                  title: 'Save remote file',
                  message: `Atomically replace ${editor.path}? External changes since load will be rejected.`,
                  confirmLabel: 'Save remote file',
                  danger: true,
                  onConfirm: () => {
                    void act(async () => {
                      const revision = await rpc<string>(
                        'SaveRemoteFile',
                        host,
                        secret,
                        editor.path,
                        editor.revision,
                        editor.text,
                      );
                      setEditor({ ...editor, revision });
                      setMessage('Saved ' + editor.path);
                    });
                  },
                })
              }
            >
              Save remote file
            </button>
          </div>
        </div>
      )}
    </section>
  );
}
