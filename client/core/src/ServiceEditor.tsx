import { useEffect, useMemo, useState } from 'react';
// Minimal local declaration lives in js-yaml.d.ts; allow consumers that only include ../core/src.
// @ts-ignore
import yaml from 'js-yaml';

interface Props {
  mode: 'edit' | 'create';
  name?: string;
  compose: string;
  env: string;
  busy: boolean;
  error?: string | null;
  onCancel: () => void;
  onSave: (name: string, compose: string, env: string) => Promise<void>;
}

type Dict = Record<string, unknown>;

interface KeyValueRow {
  key: string;
  value: string;
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

function asStrings(value: unknown): string[] {
  if (Array.isArray(value)) return value.map((v) => String(v));
  if (value === undefined || value === null || value === '') return [];
  return [String(value)];
}

function envFromCompose(value: unknown): KeyValueRow[] {
  if (Array.isArray(value)) {
    return value.map((entry) => {
      const text = String(entry);
      const idx = text.indexOf('=');
      return idx >= 0 ? { key: text.slice(0, idx), value: text.slice(idx + 1) } : { key: text, value: '' };
    });
  }
  if (value && typeof value === 'object') {
    return Object.entries(value as Dict).map(([key, val]) => ({ key, value: val === null || val === undefined ? '' : String(val) }));
  }
  return [];
}

function envToArray(rows: KeyValueRow[]): string[] {
  return rows.filter((r) => r.key.trim() !== '').map((r) => `${r.key.trim()}=${r.value}`);
}

function parseEnv(text: string): KeyValueRow[] {
  const rows: KeyValueRow[] = [];
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const idx = line.indexOf('=');
    if (idx < 0) rows.push({ key: line, value: '' });
    else rows.push({ key: line.slice(0, idx).trim(), value: line.slice(idx + 1) });
  }
  return rows;
}

function serializeEnv(rows: KeyValueRow[]): string {
  return rows
    .filter((r) => r.key.trim() !== '')
    .map((r) => `${r.key.trim()}=${r.value}`)
    .join('\n') + '\n';
}

function StrList({
  label,
  items,
  placeholder,
  onChange,
}: {
  label: string;
  items: string[];
  placeholder: string;
  onChange: (next: string[]) => void;
}) {
  return (
    <div className="kt-field">
      <span className="kt-field__label">{label}</span>
      <div className="kt-editor__rows">
        {items.map((item, index) => (
          <div className="kt-editor__row" key={index}>
            <input
              className="kt-input"
              value={item}
              placeholder={placeholder}
              onChange={(e) => {
                const next = [...items];
                next[index] = e.target.value;
                onChange(next);
              }}
            />
            <button
              type="button"
              className="kt-btn kt-btn--ghost kt-btn--sm"
              onClick={() => onChange(items.filter((_, i) => i !== index))}
              aria-label={`Remove ${label} item`}
            >
              Remove
            </button>
          </div>
        ))}
        <button type="button" className="kt-btn kt-btn--sm" onClick={() => onChange([...items, ''])}>
          Add {label.toLowerCase()}
        </button>
      </div>
    </div>
  );
}

export function ServiceEditor({ mode, name = '', compose, env, busy, error, onCancel, onSave }: Props) {
  const initial = useMemo(() => {
    try {
      const parsed = yaml.load(compose) as Dict | null;
      if (!parsed || typeof parsed !== 'object') throw new Error('Compose file is empty');
      return { doc: parsed, error: null as string | null };
    } catch (err) {
      return { doc: null as Dict | null, error: err instanceof Error ? err.message : 'Invalid YAML' };
    }
  }, [compose]);

  const [doc, setDoc] = useState<Dict | null>(() => (initial.doc ? clone(initial.doc) : null));
  const [serviceName, setServiceName] = useState(name);
  const [serviceKey, setServiceKey] = useState(() => {
    const services = initial.doc?.services as Dict | undefined;
    return services && Object.keys(services).length > 0 ? Object.keys(services)[0] : 'app';
  });
  const [envRows, setEnvRows] = useState<KeyValueRow[]>(() => parseEnv(env));
  const [containerEnv, setContainerEnv] = useState<KeyValueRow[]>(() => {
    const services = (initial.doc?.services as Dict | undefined) ?? {};
    const svc = (services[serviceKey] as Dict | undefined) ?? {};
    return envFromCompose(svc.environment);
  });
  const [localError, setLocalError] = useState<string | null>(initial.error);

  const services = (doc?.services as Dict | undefined) ?? {};
  const service = (services[serviceKey] as Dict | undefined) ?? {};

  useEffect(() => {
    const svcs = (doc?.services as Dict | undefined) ?? {};
    const svc = (svcs[serviceKey] as Dict | undefined) ?? {};
    setContainerEnv(envFromCompose(svc.environment));
    // Reload only when switching compose service keys.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serviceKey]);
  const meta = ((doc?.['x-kytkin'] as Dict | undefined) ?? {}) as Dict;

  const updateMeta = (patch: Dict) => {
    setDoc((prev) => (prev ? { ...prev, 'x-kytkin': { ...((prev['x-kytkin'] as Dict) ?? {}), ...patch } } : prev));
  };

  const updateService = (patch: Dict) => {
    setDoc((prev) => {
      if (!prev) return prev;
      const next = clone(prev);
      const svcs = (next.services as Dict) ?? {};
      const current = { ...((svcs[serviceKey] as Dict) ?? {}) };
      for (const [key, value] of Object.entries(patch)) {
        if (value === undefined || value === '') delete current[key];
        else current[key] = value;
      }
      svcs[serviceKey] = current;
      next.services = svcs;
      return next;
    });
  };

  const save = async () => {
    if (!doc) return;
    if (mode === 'create' && !/^[a-z0-9][a-z0-9_-]{0,63}$/.test(serviceName)) {
      setLocalError('Name must contain lowercase letters, digits, - or _.');
      return;
    }
    setLocalError(null);
    try {
      const next = clone(doc);
      const nextServices = clone(services);
      const target = { ...((nextServices[serviceKey] as Dict | undefined) ?? {}) };
      const cleanedEnv = envToArray(containerEnv);
      if (cleanedEnv.length > 0) target.environment = cleanedEnv;
      else delete target.environment;
      nextServices[serviceKey] = target;
      next.services = nextServices;
      const out = yaml.dump(next, { noRefs: true, lineWidth: -1 });
      await onSave(serviceName, out, serializeEnv(envRows));
    } catch (err) {
      setLocalError(err instanceof Error ? err.message : 'Save failed');
    }
  };

  if (!doc) {
    return (
      <section className="kt-panel kt-editor">
        <h2 className="kt-h2">Cannot open editor</h2>
        <p className="kt-copy kt-error-text">{initial.error || 'Invalid Compose file'}</p>
        <div className="kt-actions">
          <button type="button" className="kt-btn" onClick={onCancel}>
            Back
          </button>
        </div>
      </section>
    );
  }

  const ports = asStrings(service.ports);
  const volumes = asStrings(service.volumes);
  const devices = asStrings(service.devices);
  const command = Array.isArray(service.command) ? service.command.join(' ') : typeof service.command === 'string' ? service.command : '';
  const restart = typeof service.restart === 'string' ? service.restart : '';
  const networkMode = typeof service.network_mode === 'string' ? service.network_mode : '';

  return (
    <section className="kt-panel kt-editor">
      <div className="kt-editor__head">
        <div>
          <h2 className="kt-h2">{mode === 'create' ? 'New service' : `Edit ${serviceKey}`}</h2>
          <p className="kt-copy kt-muted">
            Saved with <code>docker compose config</code> validation and a backup of the previous files.
          </p>
        </div>
        <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={onCancel} disabled={busy}>
          Back
        </button>
      </div>

      {mode === 'create' && (
        <label className="kt-field">
          <span className="kt-field__label">Service name</span>
          <input
            className="kt-input"
            value={serviceName}
            placeholder="my-service"
            onChange={(e) => setServiceName(e.target.value)}
          />
        </label>
      )}

      {Object.keys(services).length > 1 && (
        <label className="kt-field">
          <span className="kt-field__label">Compose service</span>
          <select className="kt-input" value={serviceKey} onChange={(e) => setServiceKey(e.target.value)}>
            {Object.keys(services).map((key) => (
              <option key={key} value={key}>
                {key}
              </option>
            ))}
          </select>
        </label>
      )}

      <div className="kt-editor__grid">
        <label className="kt-field">
          <span className="kt-field__label">Image</span>
          <input
            className="kt-input"
            value={typeof service.image === 'string' ? service.image : ''}
            placeholder="ghcr.io/example/app:1.2.3"
            onChange={(e) => updateService({ image: e.target.value })}
          />
        </label>
        <label className="kt-field">
          <span className="kt-field__label">Restart policy</span>
          <select
            className="kt-input"
            value={restart}
            onChange={(e) => updateService({ restart: e.target.value || undefined })}
          >
            <option value="">default</option>
            <option value="unless-stopped">unless-stopped</option>
            <option value="always">always</option>
            <option value="on-failure">on-failure</option>
            <option value="no">no</option>
          </select>
        </label>
        <label className="kt-field">
          <span className="kt-field__label">Network mode</span>
          <select className="kt-input" value={networkMode} onChange={(e) => updateService({ network_mode: e.target.value || undefined })}>
            <option value="">default</option>
            <option value="host">host</option>
            <option value="bridge">bridge</option>
            <option value="none">none</option>
          </select>
        </label>
        <label className="kt-field">
          <span className="kt-field__label">Command (optional)</span>
          <input
            className="kt-input"
            value={command}
            onChange={(e) => {
              const text = e.target.value.trim();
              updateService({ command: text ? text.split(/\s+/) : undefined });
            }}
          />
        </label>
      </div>

      <label className="kt-check">
        <input
          type="checkbox"
          checked={service.privileged === true}
          onChange={(e) => updateService({ privileged: e.target.checked ? true : undefined })}
        />
        <span>Privileged container (full host access)</span>
      </label>

      <StrList label="Ports" items={ports} placeholder="8080:8080" onChange={(next) => updateService({ ports: next.length ? next : undefined })} />
      <StrList
        label="Volumes"
        items={volumes}
        placeholder="/host/path:/container/path:rw"
        onChange={(next) => updateService({ volumes: next.length ? next : undefined })}
      />
      <StrList
        label="Devices"
        items={devices}
        placeholder="/dev/dri:/dev/dri"
        onChange={(next) => updateService({ devices: next.length ? next : undefined })}
      />

      <div className="kt-field">
        <span className="kt-field__label">Container environment</span>
        <div className="kt-editor__rows">
          {containerEnv.map((row, index) => (
            <div className="kt-editor__row kt-editor__row--env" key={index}>
              <input
                className="kt-input"
                placeholder="KEY"
                value={row.key}
                onChange={(e) => {
                  const next = [...containerEnv];
                  next[index] = { ...next[index], key: e.target.value };
                  setContainerEnv(next);
                }}
              />
              <input
                className="kt-input"
                placeholder="value"
                value={row.value}
                onChange={(e) => {
                  const next = [...containerEnv];
                  next[index] = { ...next[index], value: e.target.value };
                  setContainerEnv(next);
                }}
              />
              <button
                type="button"
                className="kt-btn kt-btn--ghost kt-btn--sm"
                onClick={() => setContainerEnv(containerEnv.filter((_, i) => i !== index))}
              >
                Remove
              </button>
            </div>
          ))}
          <button
            type="button"
            className="kt-btn kt-btn--sm"
            onClick={() => setContainerEnv([...containerEnv, { key: '', value: '' }])}
          >
            Add environment variable
          </button>
        </div>
      </div>

      <div className="kt-editor__divider" />

      <h3 className="kt-h3">Metadata</h3>
      <div className="kt-editor__grid">
        <label className="kt-field">
          <span className="kt-field__label">Title</span>
          <input
            className="kt-input"
            value={typeof meta.title === 'string' ? meta.title : ''}
            onChange={(e) => updateMeta({ title: e.target.value })}
          />
        </label>
        <label className="kt-field">
          <span className="kt-field__label">Sleep inhibition</span>
          <select
            className="kt-input"
            value={typeof meta.inhibit === 'string' ? meta.inhibit : 'while-running'}
            onChange={(e) => updateMeta({ inhibit: e.target.value })}
          >
            <option value="while-running">while running</option>
            <option value="activity">when activity hook succeeds</option>
            <option value="false">never</option>
          </select>
        </label>
      </div>
      <label className="kt-field">
        <span className="kt-field__label">Description</span>
        <input
          className="kt-input"
          value={typeof meta.description === 'string' ? meta.description : ''}
          onChange={(e) => updateMeta({ description: e.target.value })}
        />
      </label>

      <div className="kt-editor__divider" />
      <h3 className="kt-h3">Environment file (.env)</h3>
      <p className="kt-copy kt-muted">
        Values referenced as <code>{'${KEY}'}</code> or <code>{'${KEY:-default}'}</code> in the Compose file.
      </p>
      <div className="kt-editor__rows">
        {envRows.map((row, index) => (
          <div className="kt-editor__row kt-editor__row--env" key={index}>
            <input
              className="kt-input"
              placeholder="KEY"
              value={row.key}
              onChange={(e) => {
                const next = [...envRows];
                next[index] = { ...next[index], key: e.target.value };
                setEnvRows(next);
              }}
            />
            <input
              className="kt-input"
              placeholder="value"
              value={row.value}
              onChange={(e) => {
                const next = [...envRows];
                next[index] = { ...next[index], value: e.target.value };
                setEnvRows(next);
              }}
            />
            <button
              type="button"
              className="kt-btn kt-btn--ghost kt-btn--sm"
              onClick={() => setEnvRows(envRows.filter((_, i) => i !== index))}
            >
              Remove
            </button>
          </div>
        ))}
        <button type="button" className="kt-btn kt-btn--sm" onClick={() => setEnvRows([...envRows, { key: '', value: '' }])}>
          Add variable
        </button>
      </div>

      {(localError || error) && (
        <div className="kt-alert" role="alert">
          <span>{localError || error}</span>
        </div>
      )}

      <div className="kt-actions kt-editor__actions">
        <button type="button" className="kt-btn kt-btn--primary" onClick={() => void save()} disabled={busy}>
          {busy ? 'Saving…' : 'Save service'}
        </button>
        <button type="button" className="kt-btn" onClick={onCancel} disabled={busy}>
          Cancel
        </button>
      </div>
    </section>
  );
}
