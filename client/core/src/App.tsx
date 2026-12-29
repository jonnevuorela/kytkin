import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ApiClient, ApiError } from './api';
import { ClutchIcon } from './ClutchIcon';
import { Docs } from './Docs';
import { ServiceEditor } from './ServiceEditor';
import { Setup } from './Setup';
import type {
  CatalogEntry,
  ClientConfig,
  ConnectionState,
  PowerAction,
  ServiceStatus,
  Status,
  TimelineEntry,
  UpdateStatus,
} from './types';
import type { PlatformAdapter } from './platform';

const STORAGE_KEY = 'kytkin.config.v1';
const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'services', label: 'Services' },
  { id: 'store', label: 'Store' },
  { id: 'docs', label: 'Docs' },
] as const;
type Tab = (typeof TABS)[number]['id'];

const CONN_LABEL: Record<ConnectionState, string> = {
  connecting: 'Connecting',
  online: 'Online',
  offline: 'Offline',
  auth_error: 'Auth error',
};

const PRESENCE_LABEL: Record<Status['presence'], string> = {
  ONLINE: 'Online',
  WAKING: 'Waking up',
  SLEEP: 'Sleeping',
  OFFLINE: 'Offline',
};

const PRESENCE_TONE: Record<Status['presence'], string> = {
  ONLINE: 'sage',
  WAKING: 'amber',
  SLEEP: 'steel',
  OFFLINE: 'red',
};

function loadConfig(sameOrigin: boolean): ClientConfig | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const data = JSON.parse(raw) as Partial<ClientConfig>;
    if (typeof data.token === 'string' && data.token && (sameOrigin || (typeof data.baseUrl === 'string' && data.baseUrl))) {
      return { baseUrl: sameOrigin ? window.location.origin : (data.baseUrl as string), token: data.token };
    }
  } catch {
    // broken stored config
  }
  return null;
}

function storeConfig(cfg: ClientConfig): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(cfg));
  } catch {
    // storage can be unavailable
  }
}

function formatTime(iso?: string): string {
  if (!iso) return '--';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '--';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

function formatLogTime(iso?: string): string {
  if (!iso) return '--';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '--';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function newServiceTemplate(): string {
  return `x-kytkin:
  apiVersion: kytkin/v1
  title: My service
  description: ""
  version: 0.1.0
  inhibit: while-running
services:
  app:
    image: traefik/whoami:latest
    restart: unless-stopped
    ports:
      - "\${APP_PORT:-8080}:80"
`;
}

interface EditorState {
  mode: 'edit' | 'create';
  name: string;
  compose: string;
  env: string;
}

export interface KytkinAppProps {
  adapter: PlatformAdapter;
  embedded?: boolean;
  initialConfig?: ClientConfig | null;
}

export function KytkinApp({ adapter, embedded = false, initialConfig = null }: KytkinAppProps) {
  const sameOrigin = adapter.sameOrigin === true;
  const fixedUrl = sameOrigin ? window.location.origin : undefined;
  const [cfg, setCfg] = useState<ClientConfig | null>(() => initialConfig ?? loadConfig(sameOrigin));
  const [editingConnection, setEditingConnection] = useState(false);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [status, setStatus] = useState<Status | null>(null);
  const [timeline, setTimeline] = useState<TimelineEntry[]>([]);
  const [store, setStore] = useState<CatalogEntry[]>([]);
  const [tab, setTab] = useState<Tab>('overview');
  const [editor, setEditor] = useState<EditorState | null>(null);
  const [editorError, setEditorError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [update, setUpdate] = useState<UpdateStatus | null>(null);
  const [updateOpen, setUpdateOpen] = useState(false);
  const [epicLink, setEpicLink] = useState<{ service: string; url: string } | null>(null);
  const [epicCallback, setEpicCallback] = useState('');
  const [dismissedUpdate, setDismissedUpdate] = useState<string>(() => {
    try {
      return localStorage.getItem('kytkin.update.dismissed') ?? '';
    } catch {
      return '';
    }
  });
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const client = useMemo(() => (cfg ? new ApiClient(cfg) : null), [cfg]);

  const showNotice = useCallback((text: string) => {
    setNotice(text);
    if (noticeTimer.current) clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(null), 2400);
  }, []);

  useEffect(
    () => () => {
      if (noticeTimer.current) clearTimeout(noticeTimer.current);
    },
    [],
  );

  useEffect(() => {
    if (!client) return;
    setStatus(null);
    setTimeline([]);
    setError(null);
    setConnection('connecting');
    return client.subscribe({
      onStatus: (next) => setStatus(next),
      onHistory: (entries) => setTimeline(entries.slice(-80)),
      onTimeline: (entry) =>
        setTimeline((prev) => {
          if (prev.some((e) => e.id === entry.id)) return prev;
          return [...prev, entry].slice(-80);
        }),
      onConnection: (state) => setConnection(state),
    });
  }, [client]);

  const copyCommand = async (label: string, text: string) => {
    try {
      await adapter.copyText(text);
      showNotice(`${label} copied`);
    } catch {
      setError('Clipboard is unavailable');
    }
  };

  const dismissUpdate = () => {
    if (!update?.latest_version) return;
    setDismissedUpdate(update.latest_version);
    setUpdateOpen(false);
    try {
      localStorage.setItem('kytkin.update.dismissed', update.latest_version);
    } catch {
      // storage can be unavailable
    }
  };

  const refreshStore = useCallback(async () => {
    if (!client) return;
    try {
      setStore(await client.getStore());
    } catch {
      // Store is optional while offline
    }
  }, [client]);

  useEffect(() => {
    if (connection === 'online') void refreshStore();
  }, [connection, refreshStore]);

  useEffect(() => {
    if (!client || connection !== 'online') return;
    let cancelled = false;
    const load = () => {
      client
        .getUpdate()
        .then((next) => {
          if (!cancelled) setUpdate(next);
        })
        .catch(() => undefined);
    };
    load();
    const id = setInterval(load, 10 * 60 * 1000);
    return () => {
      cancelled = true;
      clearInterval(id);
    };
  }, [client, connection]);

  useEffect(() => {
    if (!epicLink) return;
    const svc = status?.services.find((item) => item.name === epicLink.service);
    if (!svc || !svc.enabled || svc.state !== 'running') {
      setEpicLink(null);
      setEpicCallback('');
    }
  }, [status, epicLink]);

  const handleError = (err: unknown) => {
    if (err instanceof ApiError) {
      if (err.status === 401) {
        setConnection('auth_error');
        return;
      }
      setError(err.message);
      return;
    }
    setError(err instanceof Error ? err.message : 'Unexpected error');
  };

  const run = async <T,>(label: string, action: () => Promise<T>, done?: string): Promise<T | undefined> => {
    if (busy) return undefined;
    setBusy(label);
    setError(null);
    try {
      const result = await action();
      if (done) showNotice(done);
      return result;
    } catch (err) {
      handleError(err);
      throw err;
    } finally {
      setBusy(null);
    }
  };

  const power = async (action: PowerAction) => {
    if (!client) return;
    if (action === 'reboot' || action === 'poweroff') {
      const label = action === 'reboot' ? 'Restart' : 'Power off';
      if (!window.confirm(`${label} the managed machine?`)) return;
    }
    await run(`power:${action}`, () => client.requestPower(action), `${action} requested`).catch(() => undefined);
  };

  const serviceAction = async (name: string, action: 'start' | 'stop' | 'restart') => {
    if (!client) return;
    await run(`service:${name}:${action}`, () => client.serviceAction(name, action), `${name} ${action} ok`).catch(() => undefined);
  };

  const fetchEpicLink = async (name: string) => {
    if (!client) return;
    const result = await run(`epic-link:${name}`, () => client.epicLoginLink(name)).catch(() => undefined);
    if (result?.url) {
      setEpicLink({ service: name, url: result.url });
      setEpicCallback('');
    }
  };

  const completeEpicLogin = async (name: string) => {
    if (!client) return;
    const callback = epicCallback.trim();
    if (!callback) {
      setError('Paste the callback URL from the browser address bar.');
      return;
    }
    const result = await run(`epic-complete:${name}`, () => client.epicLoginComplete(name, callback)).catch(() => undefined);
    if (result) {
      setEpicLink(null);
      setEpicCallback('');
      if (result.message) showNotice(result.message);
    }
  };

  const killWolfApps = async (name: string) => {
    if (!client) return;
    if (!window.confirm('Kill all Wolf app containers? Any active stream and unsaved game progress will stop.')) return;
    const result = await run(`kill-apps:${name}`, () => client.killWolfApps(name)).catch(() => undefined);
    if (result?.message) showNotice(result.message);
  };

  const installService = async (name: string) => {
    if (!client) return;
    await run(`install:${name}`, () => client.installService(name), `${name} installed`).catch(() => undefined);
    await refreshStore();
  };

  const uninstallService = async (name: string) => {
    if (!client) return;
    if (!window.confirm(`Uninstall ${name}? Its containers and service files are removed.`)) return;
    await run(`uninstall:${name}`, () => client.uninstallService(name), `${name} uninstalled`).catch(() => undefined);
    await refreshStore();
  };

  const openEditor = (svc: ServiceStatus) => {
    const existing = store.find((e) => e.name === svc.name);
    const fallbackCompose = svc.compose || `x-kytkin:\n  title: ${svc.title || svc.name}\nservices:\n  app:\n    image: example\n`;
    setEditor({
      mode: 'edit',
      name: svc.name,
      compose: fallbackCompose || (existing ? '' : ''),
      env: svc.env || '',
    });
    setEditorError(null);
    setTab('services');
  };

  const openCreate = () => {
    const example = store.find((e) => e.name === 'example');
    void example;
    setEditor({ mode: 'create', name: 'my-service', compose: newServiceTemplate(), env: 'APP_PORT=8080\n' });
    setEditorError(null);
    setTab('services');
  };

  const saveEditor = async (name: string, compose: string, env: string) => {
    if (!client || !editor) return;
    setEditorError(null);
    try {
      if (editor.mode === 'create') await client.createService(name, compose, env);
      else await client.saveService(name, compose, env);
      setEditor(null);
      showNotice(`${name} saved`);
      await refreshStore();
    } catch (err) {
      setEditorError(err instanceof Error ? err.message : 'Save failed');
      throw err;
    }
  };

  const saveConfig = (next: ClientConfig) => {
    const saved = sameOrigin ? { ...next, baseUrl: window.location.origin } : next;
    storeConfig(saved);
    setCfg(saved);
    setEditingConnection(false);
    setConnection('connecting');
  };

  if (!cfg || editingConnection || connection === 'auth_error') {
    const authFailed = connection === 'auth_error' && !editingConnection;
    return (
      <Setup
        initial={cfg}
        title={editingConnection ? 'Connection' : authFailed ? 'Token rejected' : 'Connect to Kytkin Hub'}
        message={authFailed ? 'The Hub rejected the token (401). Check the token and Hub URL.' : undefined}
        fixedUrl={fixedUrl}
        onSave={saveConfig}
        onCancel={cfg && editingConnection ? () => setEditingConnection(false) : undefined}
      />
    );
  }

  const isBusy = busy !== null;
  const presence = status?.presence;
  const canWake = presence === 'SLEEP' || presence === 'OFFLINE';
  const canPower = presence === 'ONLINE';

  return (
    <div className={`kt-app ${embedded ? 'kt-app--compact' : ''}`}>
      <header className="kt-header">
        <div className="kt-brand">
          <ClutchIcon size={22} className="kt-brand__mark" />
          Kytkin <span className="kt-brand__tag">LAN power &amp; services</span>
        </div>
        <div className="kt-header__right">
          {status?.hub_version && <span className="kt-version">v{status.hub_version}</span>}
          <span className={`kt-conn kt-conn--${connection}`} title={`Hub: ${cfg.baseUrl}`}>
            <span className="kt-conn__dot" aria-hidden="true" />
            {CONN_LABEL[connection]}
          </span>
          <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={() => setEditingConnection(true)}>
            Connection
          </button>
        </div>
      </header>

      <nav className="kt-tabs" aria-label="Sections">
        {TABS.map((t) => (
          <button
            key={t.id}
            type="button"
            className={`kt-tabs__btn ${tab === t.id ? 'is-active' : ''}`}
            aria-current={tab === t.id ? 'page' : undefined}
            onClick={() => setTab(t.id)}
          >
            {t.label}
            {t.id === 'services' && status && status.services.length > 0 && (
              <span className="kt-tabs__count">{status.services.length}</span>
            )}
          </button>
        ))}
      </nav>

      {update &&
        update.latest_version &&
        (update.hub_update_available || update.node_update_available) &&
        update.latest_version !== dismissedUpdate && (
          <section className="kt-update" aria-label="Update available">
            <div className="kt-update__row">
              <div>
                <div className="kt-update__title">Kytkin v{update.latest_version} available</div>
                <div className="kt-update__meta">
                  Hub v{update.hub_version}
                  {update.node_version ? ` · Node v${update.node_version}` : ''}
                </div>
              </div>
              <div className="kt-actions">
                {update.release_url && (
                  <a className="kt-btn kt-btn--ghost kt-btn--sm" href={update.release_url} target="_blank" rel="noreferrer">
                    Release notes
                  </a>
                )}
                <button type="button" className="kt-btn kt-btn--sm" onClick={() => setUpdateOpen((v) => !v)}>
                  {updateOpen ? 'Hide commands' : 'Update commands'}
                </button>
                <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={dismissUpdate}>
                  Dismiss
                </button>
              </div>
            </div>
            {updateOpen && (
              <div className="kt-update__commands">
                {update.hub_update_available && update.hub_update_command && (
                  <div className="kt-update__cmd">
                    <span className="kt-update__label">Hub</span>
                    <code className="kt-code">{update.hub_update_command}</code>
                    <button
                      type="button"
                      className="kt-btn kt-btn--sm"
                      onClick={() => void copyCommand('Hub update command', update.hub_update_command!)}
                    >
                      Copy
                    </button>
                  </div>
                )}
                {update.node_update_available && update.node_update_command && (
                  <div className="kt-update__cmd">
                    <span className="kt-update__label">Node</span>
                    <code className="kt-code">{update.node_update_command}</code>
                    <button
                      type="button"
                      className="kt-btn kt-btn--sm"
                      onClick={() => void copyCommand('Node update command', update.node_update_command!)}
                    >
                      Copy
                    </button>
                  </div>
                )}
                <p className="kt-copy kt-muted kt-small">
                  Run each command on the machine it targets. Existing configuration is preserved.
                </p>
              </div>
            )}
          </section>
        )}

      {connection === 'offline' && (
        <div className="kt-banner kt-banner--offline" role="status">
          Hub unreachable. Retrying. Showing the last known state.
        </div>
      )}

      {error && (
        <div className="kt-alert" role="alert">
          <span>{error}</span>
          <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={() => setError(null)}>
            Dismiss
          </button>
        </div>
      )}

      {tab === 'docs' ? (
        <Docs />
      ) : editor ? (
        <ServiceEditor
          mode={editor.mode}
          name={editor.name}
          compose={editor.compose}
          env={editor.env}
          busy={isBusy}
          error={editorError}
          onCancel={() => {
            setEditor(null);
            setEditorError(null);
          }}
          onSave={saveEditor}
        />
      ) : !status ? (
        <main className="kt-grid">
          <section className="kt-panel kt-placeholder" aria-live="polite">
            <h2 className="kt-h2">{connection === 'offline' ? 'Hub unreachable' : 'Connecting to Hub'}</h2>
            <p className="kt-copy kt-muted">
              {connection === 'offline' ? 'Retrying with backoff. Check the Hub URL and that the service is running.' : 'Waiting for the first state snapshot.'}
            </p>
          </section>
        </main>
      ) : tab === 'overview' ? (
        <main className="kt-grid">
          <section className="kt-col kt-col--main">
            <section className="kt-panel kt-power">
              <div className="kt-power__head">
                <div>
                  <p className="kt-eyebrow">Managed machine</p>
                  <h2 className={`kt-power__state kt-tone--${PRESENCE_TONE[status.presence]}`}>{PRESENCE_LABEL[status.presence]}</h2>
                </div>
                <dl className="kt-power__meta">
                  <div>
                    <dt>Last check-in</dt>
                    <dd>{formatTime(status.last_seen)}</dd>
                  </div>
                  {status.node_hostname && (
                    <div>
                      <dt>Node</dt>
                      <dd>{status.node_hostname}</dd>
                    </div>
                  )}
                  {status.node_mac && (
                    <div>
                      <dt>Node MAC</dt>
                      <dd>{status.node_mac}</dd>
                    </div>
                  )}
                  {status.wake_deadline && (
                    <div>
                      <dt>Wake deadline</dt>
                      <dd>{formatTime(status.wake_deadline)}</dd>
                    </div>
                  )}
                </dl>
              </div>

              <div className="kt-power__actions">
                {canWake && (
                  <button type="button" className="kt-btn kt-btn--primary kt-btn--lg" onClick={() => void power('wake')} disabled={isBusy}>
                    Wake machine
                  </button>
                )}
                <button type="button" className="kt-btn kt-btn--ghost" onClick={() => void power('suspend')} disabled={isBusy || !canPower}>
                  Sleep
                </button>
                <button type="button" className="kt-btn kt-btn--ghost" onClick={() => void power('reboot')} disabled={isBusy || !canPower}>
                  Restart
                </button>
                <button type="button" className="kt-btn kt-btn--ghost" onClick={() => void power('poweroff')} disabled={isBusy || !canPower}>
                  Power off
                </button>
              </div>
              {status.last_error && <p className="kt-copy kt-error-text">{status.last_error}</p>}
              {isBusy && <p className="kt-copy kt-muted">Working: {busy}</p>}
            </section>

            <section className="kt-panel">
              <h2 className="kt-h2">Keeping the machine awake</h2>
              {status.inhibitors.length === 0 ? (
                <p className="kt-copy kt-muted">No Kytkin service is currently inhibiting sleep.</p>
              ) : (
                <ul className="kt-chips" aria-label="Sleep inhibitors">
                  {status.inhibitors.map((inh, i) => (
                    <li key={`${inh.kind}-${i}`} className="kt-chip">
                      {inh.detail || inh.kind}
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </section>

          <section className="kt-col kt-col--side">
            <section className="kt-panel">
              <h2 className="kt-h2">History</h2>
              {timeline.length === 0 ? (
                <p className="kt-copy kt-muted">No events yet.</p>
              ) : (
                <ol className="kt-log">
                  {[...timeline].reverse().slice(0, 20).map((entry) => (
                    <li key={entry.id} className={`kt-log__item kt-log__item--${entry.kind}`}>
                      <span className="kt-log__time">{formatLogTime(entry.time)}</span>
                      <span className="kt-log__msg">{entry.message}</span>
                    </li>
                  ))}
                </ol>
              )}
            </section>
          </section>
        </main>
      ) : tab === 'services' ? (
        <main className="kt-stack">
          <div className="kt-section-head">
            <div>
              <h2 className="kt-h2">Services</h2>
              <p className="kt-copy kt-muted">Enabled services start with the Node and are restarted if they stop.</p>
            </div>
            <button type="button" className="kt-btn kt-btn--sm" onClick={openCreate} disabled={isBusy}>
              New service
            </button>
          </div>
          {status.services.length === 0 ? (
            <section className="kt-panel kt-placeholder">
              <h2 className="kt-h2">No services installed</h2>
              <p className="kt-copy kt-muted">Install a service from the Store or create a custom Compose service.</p>
            </section>
          ) : (
            <div className="kt-cards">
              {status.services.map((svc) => (
                <article className="kt-panel kt-service" key={svc.name}>
                  <div className="kt-service__head">
                    <span className="kt-service__icon" aria-hidden="true">
                      {svc.icon ? <img src={svc.icon} alt="" /> : (svc.title || svc.name).slice(0, 1).toUpperCase()}
                    </span>
                    <div className="kt-service__title">
                      <h3 className="kt-h3">{svc.title || svc.name}</h3>
                      <p className="kt-copy kt-muted kt-small">{svc.description}</p>
                    </div>
                    <span className={`kt-state kt-state--${svc.state}`}>
                      {svc.enabled ? (svc.state === 'running' ? (svc.health === 'unhealthy' ? 'unhealthy' : 'running') : svc.state) : 'disabled'}
                    </span>
                  </div>
                  {svc.error && <p className="kt-copy kt-error-text">{svc.error}</p>}
                  {svc.endpoints && svc.endpoints.length > 0 && (
                    <div className="kt-service__endpoints">
                      {svc.endpoints.map((ep, index) => {
                        const target = ep.value || ep.url || '';
                        if (!target) return null;
                        return (
                          <div className="kt-endpoint" key={`${ep.label}-${index}`}>
                            <div className="kt-endpoint__copy">
                              <span className="kt-endpoint__label">{ep.label}</span>
                              <code className="kt-endpoint__value">{target}</code>
                            </div>
                            <div className="kt-endpoint__actions">
                              {ep.url && /^https?:\/\//i.test(ep.url) && (
                                <a className="kt-link" href={ep.url} target="_blank" rel="noreferrer">
                                  Open
                                </a>
                              )}
                              <button
                                type="button"
                                className="kt-btn kt-btn--ghost kt-btn--sm"
                                onClick={() => void copyCommand(ep.label, target)}
                              >
                                Copy
                              </button>
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                  {svc.name === 'stream' && svc.enabled && svc.state === 'running' && (
                    <div className="kt-stream-tools">
                      <div className="kt-actions">
                        <button
                          type="button"
                          className="kt-btn kt-btn--sm"
                          onClick={() => void fetchEpicLink(svc.name)}
                          disabled={isBusy}
                        >
                          Epic login link
                        </button>
                        <button
                          type="button"
                          className="kt-btn kt-btn--danger kt-btn--sm"
                          onClick={() => void killWolfApps(svc.name)}
                          disabled={isBusy}
                        >
                          Kill Wolf apps
                        </button>
                      </div>
                      {epicLink?.service === svc.name && (
                        <div className="kt-epic-login">
                          <p className="kt-copy kt-muted kt-small">
                            Open the sign-in link and log in. The browser will then show a connection error for 127.0.0.1. Copy that address bar URL and paste it here.
                          </p>
                          <div className="kt-endpoint">
                            <div className="kt-endpoint__copy">
                              <span className="kt-endpoint__label">Epic sign-in link</span>
                              <code className="kt-endpoint__value">{epicLink.url}</code>
                            </div>
                            <div className="kt-endpoint__actions">
                              <a className="kt-link" href={epicLink.url} target="_blank" rel="noreferrer">
                                Open
                              </a>
                              <button
                                type="button"
                                className="kt-btn kt-btn--ghost kt-btn--sm"
                                onClick={() => void copyCommand('Epic sign-in link', epicLink.url)}
                              >
                                Copy
                              </button>
                            </div>
                          </div>
                          <div className="kt-epic-login__row">
                            <input
                              className="kt-input"
                              type="url"
                              aria-label="Epic callback URL"
                              placeholder="http://127.0.0.1:.../launcher/authorized?..."
                              value={epicCallback}
                              onChange={(event) => setEpicCallback(event.target.value)}
                            />
                            <button
                              type="button"
                              className="kt-btn kt-btn--primary kt-btn--sm"
                              onClick={() => void completeEpicLogin(svc.name)}
                              disabled={isBusy || !epicCallback.trim()}
                            >
                              Complete login
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  )}
                  <div className="kt-actions kt-service__actions">
                    {svc.enabled ? (
                      <button type="button" className="kt-btn kt-btn--primary kt-btn--sm" onClick={() => void serviceAction(svc.name, 'stop')} disabled={isBusy}>
                        Stop
                      </button>
                    ) : (
                      <button type="button" className="kt-btn kt-btn--primary kt-btn--sm" onClick={() => void serviceAction(svc.name, 'start')} disabled={isBusy}>
                        Start
                      </button>
                    )}
                    <button type="button" className="kt-btn kt-btn--sm" onClick={() => void serviceAction(svc.name, 'restart')} disabled={isBusy}>
                      Restart
                    </button>
                    <button type="button" className="kt-btn kt-btn--sm" onClick={() => openEditor(svc)} disabled={isBusy}>
                      Edit
                    </button>
                    <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={() => void uninstallService(svc.name)} disabled={isBusy}>
                      Uninstall
                    </button>
                  </div>
                </article>
              ))}
            </div>
          )}
        </main>
      ) : (
        <main className="kt-stack">
          <div className="kt-section-head">
            <div>
              <h2 className="kt-h2">Store</h2>
              <p className="kt-copy kt-muted">Service packages bundled with Kytkin. Added by pull request to the service catalog.</p>
            </div>
            <button type="button" className="kt-btn kt-btn--sm" onClick={() => void refreshStore()} disabled={connection !== 'online'}>
              Refresh
            </button>
          </div>
          {store.length === 0 ? (
            <section className="kt-panel kt-placeholder">
              <p className="kt-copy kt-muted">No catalog entries found. Check <code>KYTKIN_CATALOG_DIR</code> on the Hub.</p>
            </section>
          ) : (
            <div className="kt-cards">
              {store.map((entry) => (
                <article className="kt-panel kt-service" key={entry.name}>
                  <div className="kt-service__head">
                    <span className="kt-service__icon" aria-hidden="true">
                      {entry.icon ? <img src={entry.icon} alt="" /> : entry.title.slice(0, 1).toUpperCase()}
                    </span>
                    <div className="kt-service__title">
                      <h3 className="kt-h3">{entry.title}</h3>
                      <p className="kt-copy kt-muted kt-small">{entry.description}</p>
                    </div>
                    {entry.installed && <span className="kt-state kt-state--installed">installed</span>}
                  </div>
                  {entry.inputs && entry.inputs.length > 0 && (
                    <p className="kt-copy kt-muted kt-small">
                      Configurable: {entry.inputs.map((i) => i.label).join(', ')}
                    </p>
                  )}
                  <div className="kt-actions">
                    <button
                      type="button"
                      className="kt-btn kt-btn--primary kt-btn--sm"
                      onClick={() => void installService(entry.name)}
                      disabled={isBusy || entry.installed}
                    >
                      {entry.installed ? 'Installed' : 'Install'}
                    </button>
                  </div>
                </article>
              ))}
            </div>
          )}
        </main>
      )}

      {notice && (
        <div className="kt-notice" role="status">
          {notice}
        </div>
      )}
    </div>
  );
}
