import { useCallback, useEffect, useState } from 'react';
import { callable, definePlugin } from '@decky/api';
import { ButtonItem, PanelSection, PanelSectionRow, TextField } from '@decky/ui';
import type { ClientConfig, ConnectionState, PowerAction, ServiceStatus, Status } from '@kytkin/core/client';

const STORAGE_KEY = 'kytkin.config.v1';

interface ProxyResult {
  ok: boolean;
  status?: number;
  body?: string;
  error?: string;
}

interface MoonlightResult {
  ok: boolean;
  error?: string;
}

const proxyCall = callable<[string, string, string, string, string], ProxyResult>('proxy');
const launchMoonlight = callable<[], MoonlightResult>('launch_moonlight');

function loadConfig(): ClientConfig | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const data = JSON.parse(raw) as Partial<ClientConfig>;
    if (typeof data.baseUrl === 'string' && data.baseUrl && typeof data.token === 'string' && data.token) {
      return { baseUrl: data.baseUrl, token: data.token };
    }
  } catch {
    // ignore broken config
  }
  return null;
}

function storeConfig(cfg: ClientConfig): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(cfg));
  } catch {
    // storage unavailable
  }
}

async function api(cfg: ClientConfig, method: string, path: string, body?: unknown): Promise<unknown> {
  const res = await proxyCall(method, cfg.baseUrl, cfg.token, path, body === undefined ? '' : JSON.stringify(body));
  if (!res.ok) throw new Error(res.error ?? 'Kytkin Hub unreachable');
  const code = res.status ?? 0;
  const text = res.body ?? '';
  if (code < 200 || code >= 300) {
    let message = text.trim() || `Request failed (HTTP ${code})`;
    try {
      const parsed = JSON.parse(text) as { message?: string };
      if (typeof parsed.message === 'string') message = parsed.message;
    } catch {
      // not JSON
    }
    const err = new Error(message) as Error & { status?: number };
    err.status = code;
    throw err;
  }
  return text ? JSON.parse(text) : null;
}

const PRESENCE_LABEL: Record<Status['presence'], string> = {
  ONLINE: 'Online',
  WAKING: 'Waking up',
  SLEEP: 'Sleeping',
  OFFLINE: 'Offline',
};

function RowButton({ label, onClick, disabled = false }: { label: string; onClick: () => void; disabled?: boolean }) {
  return (
    <ButtonItem layout="below" onClick={onClick} disabled={disabled}>
      <span style={{ fontWeight: 600 }}>{label}</span>
    </ButtonItem>
  );
}

function Content() {
  const [cfg, setCfg] = useState<ClientConfig | null>(() => loadConfig());
  const [url, setUrl] = useState(cfg?.baseUrl ?? '');
  const [token, setToken] = useState(cfg?.token ?? '');
  const [editing, setEditing] = useState(false);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [status, setStatus] = useState<Status | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const refresh = useCallback(async (current: ClientConfig) => {
    try {
      const next = (await api(current, 'GET', '/api/v1/status')) as Status;
      setStatus(next);
      setConnection('online');
      setError(null);
    } catch (err) {
      const statusCode = (err as { status?: number }).status;
      if (statusCode === 401) setConnection('auth_error');
      else setConnection('offline');
    }
  }, []);

  useEffect(() => {
    if (!cfg || editing) return;
    setConnection('connecting');
    void refresh(cfg);
    const id = setInterval(() => void refresh(cfg), 2000);
    return () => clearInterval(id);
  }, [cfg, editing, refresh]);

  const run = async (label: string, action: () => Promise<unknown>) => {
    if (!cfg || busy) return;
    setBusy(label);
    setError(null);
    try {
      await action();
      await refresh(cfg);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Request failed');
    } finally {
      setBusy(null);
    }
  };

  const saveConnection = () => {
    const base = url.trim().replace(/\/+$/, '');
    if (/[<>]/.test(base) || /[<>]/.test(token)) {
      setError('Replace the <...> placeholders with the real Hub URL and token.');
      return;
    }
    if (!/^https?:\/\/\S+$/i.test(base) || !token.trim()) {
      setError('Enter a full Hub URL and access token.');
      return;
    }
    const saved = { baseUrl: base, token: token.trim() };
    storeConfig(saved);
    setCfg(saved);
    setEditing(false);
    setError(null);
  };

  const power = (action: PowerAction) => {
    if (!cfg) return;
    void run(action, () => api(cfg, 'POST', '/api/v1/power', { action }));
  };

  const serviceAction = (svc: ServiceStatus, action: 'start' | 'stop' | 'restart') => {
    if (!cfg) return;
    void run(`${svc.name}:${action}`, () => api(cfg, 'POST', `/api/v1/services/${encodeURIComponent(svc.name)}/${action}`));
  };

  if (!cfg || editing || connection === 'auth_error') {
    const authFailed = connection === 'auth_error' && !editing;
    return (
      <div style={{ padding: '8px 0' }}>
        <PanelSection title={authFailed ? 'Token rejected' : 'Kytkin Hub connection'}>
          {authFailed && (
            <PanelSectionRow>
              <div style={{ color: '#e08a3c', fontSize: 12 }}>Check the Hub URL and access token.</div>
            </PanelSectionRow>
          )}
          <PanelSectionRow>
            <TextField
              label="Hub URL"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              mustBeURL
              placeholder="http://<HUB-ADDRESS>:8788"
            />
          </PanelSectionRow>
          <PanelSectionRow>
            <TextField label="Access token" value={token} onChange={(e) => setToken(e.target.value)} bIsPassword />
          </PanelSectionRow>
          {error && (
            <PanelSectionRow>
              <div style={{ color: '#c94a4a', fontSize: 12 }}>{error}</div>
            </PanelSectionRow>
          )}
          <PanelSectionRow>
            <RowButton label="Save connection" onClick={saveConnection} disabled={!url.trim() || !token.trim()} />
          </PanelSectionRow>
          {cfg && editing && !authFailed && (
            <PanelSectionRow>
              <RowButton
                label="Cancel"
                onClick={() => {
                  setEditing(false);
                  setUrl(cfg.baseUrl);
                  setToken(cfg.token);
                  setError(null);
                }}
              />
            </PanelSectionRow>
          )}
        </PanelSection>
      </div>
    );
  }

  const isBusy = busy !== null;
  const presence = status?.presence;
  const online = presence === 'ONLINE';

  return (
    <div style={{ padding: '4px 0' }}>
      <PanelSection title="Machine" spinner={isBusy}>
        <PanelSectionRow>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 13 }}>
            <span style={{ fontWeight: 600 }}>{status ? PRESENCE_LABEL[status.presence] : 'Connecting…'}</span>
            <span style={{ color: connection === 'online' ? '#4e9f72' : '#e08a3c', fontSize: 11 }}>
              {connection === 'online' ? 'Hub connected' : connection === 'offline' ? 'Hub unreachable' : 'Connecting'}
            </span>
          </div>
        </PanelSectionRow>
        {status?.inhibitors && status.inhibitors.length > 0 && (
          <PanelSectionRow>
            <div style={{ fontSize: 11, color: '#9aa3ae' }}>
              Awake: {status.inhibitors.map((i) => i.detail || i.kind).join('; ')}
            </div>
          </PanelSectionRow>
        )}
        {!online && (
          <PanelSectionRow>
            <RowButton label="Wake machine" onClick={() => power('wake')} disabled={isBusy} />
          </PanelSectionRow>
        )}
        {online && (
          <>
            <PanelSectionRow>
              <RowButton label="Sleep" onClick={() => power('suspend')} disabled={isBusy} />
            </PanelSectionRow>
            <PanelSectionRow>
              <RowButton label="Restart" onClick={() => power('reboot')} disabled={isBusy} />
            </PanelSectionRow>
            <PanelSectionRow>
              <RowButton label="Power off" onClick={() => power('poweroff')} disabled={isBusy} />
            </PanelSectionRow>
          </>
        )}
        {error && (
          <PanelSectionRow>
            <div style={{ color: '#c94a4a', fontSize: 12 }}>{error}</div>
          </PanelSectionRow>
        )}
      </PanelSection>

      {status && status.services.length > 0 && (
        <PanelSection title="Services">
          {status.services.map((svc) => (
            <PanelSectionRow key={svc.name}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 4, width: '100%' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
                  <span style={{ fontWeight: 600 }}>{svc.title || svc.name}</span>
                  <span style={{ fontSize: 11, color: svc.enabled ? '#4e9f72' : '#9aa3ae' }}>
                    {svc.enabled ? svc.state : 'disabled'}
                  </span>
                </div>
                {svc.error && <span style={{ fontSize: 11, color: '#c94a4a' }}>{svc.error}</span>}
                <div style={{ display: 'flex', gap: 6 }}>
                  {svc.enabled ? (
                    <RowButton label="Stop" onClick={() => serviceAction(svc, 'stop')} disabled={isBusy} />
                  ) : (
                    <RowButton label="Start" onClick={() => serviceAction(svc, 'start')} disabled={isBusy} />
                  )}
                  <RowButton label="Restart" onClick={() => serviceAction(svc, 'restart')} disabled={isBusy} />
                </div>
              </div>
            </PanelSectionRow>
          ))}
        </PanelSection>
      )}

      <PanelSection title="Connection">
        <PanelSectionRow>
          <RowButton
            label="Moonlight"
            onClick={() => {
              void launchMoonlight().then((res) => {
                if (!res.ok) setError(res.error ?? 'Could not launch Moonlight');
              });
            }}
            disabled={isBusy}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <RowButton
            label="Change Hub connection"
            onClick={() => {
              setEditing(true);
              setUrl(cfg.baseUrl);
              setToken(cfg.token);
            }}
          />
        </PanelSectionRow>
      </PanelSection>
    </div>
  );
}

export default definePlugin(() => ({
  name: 'Kytkin',
  titleView: <div>Kytkin</div>,
  content: <Content />,
  icon: (
    <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true">
      <rect x="2" y="2" width="20" height="20" rx="4" fill="#181b1f" stroke="#e08a3c" strokeWidth="2" />
      <rect x="5" y="10" width="14" height="4" rx="2" fill="#3d94a1" />
      <circle cx="15" cy="12" r="2" fill="#e8ecf0" />
    </svg>
  ),
}));
