import { useState } from 'react';
import { parse, stringify } from 'yaml';

type Entry = {
  id: number;
  name: string;
  image: string;
  ports: string;
  environment: string;
  volumes: string;
  restart: string;
  extra: Record<string, unknown>;
};

const fresh = (id: number): Entry => ({
  id,
  name: 'service' + id,
  image: '',
  ports: '',
  environment: '',
  volumes: '',
  restart: 'unless-stopped',
  extra: {},
});

const lines = (text: string) =>
  text
    .split('\n')
    .map((s) => s.trim())
    .filter(Boolean);

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function serializeList(value: unknown, label: string): string {
  if (value === undefined || value === null) return '';
  if (Array.isArray(value)) {
    return value
      .map((item) => {
        if (typeof item === 'string' || typeof item === 'number' || typeof item === 'boolean') {
          return String(item);
        }
        throw Error(`Unsupported complex entry in ${label}; edit it in raw YAML.`);
      })
      .join('\n');
  }
  if (label === 'environment' && isRecord(value)) {
    return Object.entries(value)
      .map(([k, v]) => `${k}=${v ?? ''}`)
      .join('\n');
  }
  throw Error(`Unsupported ${label} format; edit it in raw YAML.`);
}

function parseCompose(yamlText: string): { entries: Entry[]; topExtra: Record<string, unknown> } {
  const parsed: unknown = parse(yamlText);
  if (!isRecord(parsed)) {
    throw Error('Compose document must be a YAML mapping at the top level.');
  }
  const servicesRaw = parsed.services;
  if (!isRecord(servicesRaw)) {
    throw Error('Compose document must contain a "services" mapping.');
  }
  const topExtra: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(parsed)) {
    if (k !== 'services') topExtra[k] = v;
  }

  const entries: Entry[] = [];
  let nextId = 1;
  for (const [name, svcRaw] of Object.entries(servicesRaw)) {
    if (!isRecord(svcRaw)) {
      throw Error(`Service "${name}" must be a mapping.`);
    }
    const extra: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(svcRaw)) {
      if (!['image', 'ports', 'environment', 'volumes', 'restart'].includes(k)) {
        extra[k] = v;
      }
    }
    entries.push({
      id: nextId++,
      name,
      image: typeof svcRaw.image === 'string' ? svcRaw.image : '',
      ports: serializeList(svcRaw.ports, `${name}.ports`),
      environment: serializeList(svcRaw.environment, `${name}.environment`),
      volumes: serializeList(svcRaw.volumes, `${name}.volumes`),
      restart: typeof svcRaw.restart === 'string' ? svcRaw.restart : 'no',
      extra,
    });
  }
  if (!entries.length) {
    throw Error('No services found in Compose document.');
  }
  return { entries, topExtra };
}

function generate(entries: Entry[], topExtra: Record<string, unknown>): string {
  const seen = new Set<string>();
  const services: Record<string, unknown> = {};
  for (const e of entries) {
    if (!/^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(e.name) || seen.has(e.name)) {
      throw Error('Use unique valid service names.');
    }
    if (!e.image.trim() && !e.extra.build) {
      throw Error(`Service "${e.name}" requires an image reference (or existing build section).`);
    }
    seen.add(e.name);
    const svc: Record<string, unknown> = { ...e.extra };
    if (e.image.trim()) svc.image = e.image.trim();
    if (e.restart) svc.restart = e.restart;

    const ports = lines(e.ports);
    if (ports.length) svc.ports = ports;
    else delete svc.ports;

    const env = lines(e.environment);
    if (env.length) {
      if (env.some((x) => !x.includes('='))) {
        throw Error('Environment entries must use KEY=value.');
      }
      svc.environment = env;
    } else {
      delete svc.environment;
    }

    const vols = lines(e.volumes);
    if (vols.length) svc.volumes = vols;
    else delete svc.volumes;

    services[e.name] = svc;
  }
  const doc: Record<string, unknown> = { ...topExtra, services };
  return stringify(doc, { indent: 2, lineWidth: 0 });
}

export function StackDesigner({
  currentYaml,
  onGenerate,
  disabled,
}: {
  currentYaml?: string;
  onGenerate: (yaml: string) => void;
  disabled: boolean;
}) {
  const [entries, setEntries] = useState<Entry[]>([
    { ...fresh(1), name: 'web', image: 'nginx:alpine', ports: '127.0.0.1:8080:80' },
  ]);
  const [topExtra, setTopExtra] = useState<Record<string, unknown>>({});
  const [next, setNext] = useState(2);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  function change(id: number, field: keyof Omit<Entry, 'id' | 'extra'>, value: string) {
    setEntries((prev) => prev.map((x) => (x.id === id ? { ...x, [field]: value } : x)));
  }

  function importFromYaml() {
    if (!currentYaml) return;
    try {
      const parsed = parseCompose(currentYaml);
      setEntries(parsed.entries);
      setTopExtra(parsed.topExtra);
      setNext(parsed.entries.length + 1);
      setError('');
      setNotice(
        `Loaded ${parsed.entries.length} service(s). Top-level and extra service keys are preserved on export.`,
      );
    } catch (e) {
      setError(String(e));
      setNotice('');
    }
  }

  return (
    <details className="designer">
      <summary>Visual Compose designer (round-trip)</summary>
      <p className="muted">
        Parse existing Compose YAML into the visual form (preserving unknown top-level and service keys such as networks, volumes, healthchecks, and depends_on), edit services, and apply back to YAML. Review before saving or deploying; YAML comments are not preserved on round-trip export.
      </p>
      <div className="actions">
        <button type="button" disabled={disabled || !currentYaml} onClick={importFromYaml}>
          Load from current YAML
        </button>
        {Object.keys(topExtra).length > 0 && (
          <small>Preserving top-level keys: {Object.keys(topExtra).join(', ')}</small>
        )}
      </div>
      {notice && <p className="status-note">{notice}</p>}
      {entries.map((e) => (
        <fieldset key={e.id} disabled={disabled}>
          <legend>{e.name || 'Service'}</legend>
          <div className="transfer">
            <label>
              Service name
              <input value={e.name} onChange={(v) => change(e.id, 'name', v.target.value)} />
            </label>
            <label>
              Image
              <input value={e.image} onChange={(v) => change(e.id, 'image', v.target.value)} />
            </label>
            <label>
              Port mappings (one per line)
              <textarea
                rows={2}
                placeholder="127.0.0.1:8080:80"
                value={e.ports}
                onChange={(v) => change(e.id, 'ports', v.target.value)}
              />
            </label>
            <label>
              Environment (KEY=value per line)
              <textarea
                rows={2}
                placeholder="APP_ENV=production"
                value={e.environment}
                onChange={(v) => change(e.id, 'environment', v.target.value)}
              />
            </label>
            <label>
              Volume mounts (one per line)
              <textarea
                rows={2}
                placeholder="./data:/data"
                value={e.volumes}
                onChange={(v) => change(e.id, 'volumes', v.target.value)}
              />
            </label>
            <label>
              Restart policy
              <select value={e.restart} onChange={(v) => change(e.id, 'restart', v.target.value)}>
                {['no', 'always', 'on-failure', 'unless-stopped'].map((p) => (
                  <option key={p}>{p}</option>
                ))}
              </select>
            </label>
          </div>
          {Object.keys(e.extra).length > 0 && (
            <small>Preserved extra keys: {Object.keys(e.extra).join(', ')}</small>
          )}
          <div className="actions">
            <button
              type="button"
              className="btn-compact"
              disabled={entries.length <= 1}
              onClick={() => setEntries((prev) => prev.filter((x) => x.id !== e.id))}
            >
              Remove service
            </button>
          </div>
        </fieldset>
      ))}
      {error && (
        <div role="alert" className="error">
          <span>{error}</span>
        </div>
      )}
      <div className="actions">
        <button
          type="button"
          disabled={disabled || entries.length >= 20}
          onClick={() => {
            setEntries([...entries, fresh(next)]);
            setNext(next + 1);
          }}
        >
          Add service
        </button>
        <button
          type="button"
          className="primary"
          disabled={disabled}
          onClick={() => {
            try {
              onGenerate(generate(entries, topExtra));
              setError('');
              setNotice('Applied visual changes to the YAML editor.');
            } catch (e) {
              setError(String(e));
            }
          }}
        >
          Apply to YAML editor
        </button>
      </div>
    </details>
  );
}
