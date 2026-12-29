import { useCallback, useEffect, useRef, useState } from 'react';
import { callable, definePlugin } from '@decky/api';
import { ButtonItem, ConfirmModal, PanelSection, PanelSectionRow, TextField, showModal } from '@decky/ui';
import { ClutchIcon, copyTextFallback } from '@kytkin/core/client';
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

interface UpdateResult {
  ok: boolean;
  current_version?: string;
  latest_version?: string | null;
  has_update?: boolean;
  tag_name?: string;
  html_url?: string;
  asset_name?: string;
  asset_url?: string;
  message?: string;
  error?: string;
}

interface DownloadResult {
  ok: boolean;
  path?: string;
  name?: string;
  sha256?: string;
  error?: string;
}

interface DeckyBackendCall {
  call?: (route: string, ...args: unknown[]) => Promise<unknown>;
}

declare global {
  interface Window {
    DeckyBackend?: DeckyBackendCall;
  }
}

const proxyCall = callable<[string, string, string, string, string], ProxyResult>('proxy');
const launchMoonlight = callable<[], MoonlightResult>('launch_moonlight');
const checkUpdate = callable<[], UpdateResult>('check_update');
const downloadUpdate = callable<[string, string], DownloadResult>('download_update');
const openUpdatePage = callable<[string], MoonlightResult>('open_update_page');
const getPluginVersion = callable<[], string>('get_version');

async function installPluginViaLoader(artifact: string, version: string, hash: string): Promise<void> {
  const backend = window.DeckyBackend;
  if (!backend || typeof backend.call !== 'function') {
    throw new Error('Decky Loader install API is unavailable');
  }
  await backend.call('utilities/install_plugin', artifact, 'Kytkin', version, hash, 2);
}

function loadConfig(): ClientConfig | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const data = JSON.parse(raw) as Partial<ClientConfig>;
    if (typeof data.baseUrl === 'string' && data.baseUrl && typeof data.token === 'string' && data.token) {
      return { baseUrl: data.baseUrl, token: data.token };
    }
  } catch {
    // ignore broken storage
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

type IconName =
  | 'wake'
  | 'moon'
  | 'restart'
  | 'power'
  | 'launch'
  | 'settings'
  | 'update'
  | 'chip'
  | 'stream'
  | 'close'
  | 'check'
  | 'warn'
  | 'copy';

function Icon({ name, size = 20 }: { name: IconName; size?: number }) {
  const common = {
    width: size,
    height: size,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 1.8,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
    'aria-hidden': true,
  };
  switch (name) {
    case 'wake':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="4.2" />
          <path d="M12 2.5v2.2M12 19.3v2.2M2.5 12h2.2M19.3 12h2.2M5.3 5.3l1.6 1.6M17.1 17.1l1.6 1.6M18.7 5.3l-1.6 1.6M6.9 17.1l-1.6 1.6" />
        </svg>
      );
    case 'moon':
      return (
        <svg {...common}>
          <path d="M20 14.5A8.5 8.5 0 0 1 9.5 4 8.5 8.5 0 1 0 20 14.5Z" />
        </svg>
      );
    case 'restart':
      return (
        <svg {...common}>
          <path d="M20 12a8 8 0 1 1-2.3-5.6" />
          <path d="M20 4v5h-5" />
        </svg>
      );
    case 'power':
      return (
        <svg {...common}>
          <path d="M12 3v9" />
          <path d="M6.5 6.5a8 8 0 1 0 11 0" />
        </svg>
      );
    case 'launch':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="9" />
          <path d="m10 8 6 4-6 4z" fill="currentColor" stroke="none" />
        </svg>
      );
    case 'settings':
      return (
        <svg {...common}>
          <path d="M4 7h8M16 7h4M4 17h4M12 17h8M4 12h16" />
          <circle cx="14" cy="7" r="2" />
          <circle cx="10" cy="17" r="2" />
          <circle cx="12" cy="12" r="2" />
        </svg>
      );
    case 'update':
      return (
        <svg {...common}>
          <path d="M20 12a8 8 0 0 1-14.2 4.9M4 12a8 8 0 0 1 14.2-4.9" />
          <path d="M20 4v5h-5M4 20v-5h5" />
        </svg>
      );
    case 'chip':
      return (
        <svg {...common}>
          <rect x="7" y="7" width="10" height="10" rx="2" />
          <path d="M9 3v4M15 3v4M9 17v4M15 17v4M3 9h4M3 15h4M17 9h4M17 15h4" />
          <circle cx="12" cy="12" r="2" />
        </svg>
      );
    case 'stream':
      return (
        <svg {...common}>
          <rect x="3" y="4" width="18" height="12" rx="2.2" />
          <path d="M8 20h8M12 16v4" />
          <path d="m10 8 5 2-5 2z" fill="currentColor" stroke="none" />
        </svg>
      );
    case 'close':
      return (
        <svg {...common}>
          <path d="m6 6 12 12M18 6 6 18" />
        </svg>
      );
    case 'check':
      return (
        <svg {...common}>
          <path d="m5 12.5 4.5 4.5L19 7" />
        </svg>
      );
    case 'warn':
      return (
        <svg {...common}>
          <path d="m12 3 9 16H3L12 3Z" />
          <path d="M12 9v5" />
          <circle cx="12" cy="17" r="0.9" fill="currentColor" stroke="none" />
        </svg>
      );
    case 'copy':
      return (
        <svg {...common}>
          <rect x="9" y="9" width="11" height="11" rx="2" />
          <path d="M15 9V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h3" />
        </svg>
      );
  }
}

interface ActionButtonProps {
  icon?: IconName;
  label: string;
  description?: string;
  onClick: () => void;
  disabled?: boolean;
  danger?: boolean;
}

function ActionButton({ icon, label, description, onClick, disabled = false, danger = false }: ActionButtonProps) {
  return (
    <ButtonItem layout="below" onClick={onClick} disabled={disabled}>
      <span className={`k-action ${danger ? 'k-action-danger' : ''}`}>
        {icon && (
          <span className="k-action-icon">
            <Icon name={icon} size={19} />
          </span>
        )}
        <span className="k-action-copy">
          <span className="k-action-title">{label}</span>
          {description && <span className="k-action-desc">{description}</span>}
        </span>
      </span>
    </ButtonItem>
  );
}

const STYLES = `
.k-root {
  --k-text: #f4f7fa;
  --k-muted: rgba(232, 241, 250, 0.62);
  --k-accent: #f0a24a;
  --k-accent-rgb: 240, 162, 74;
  box-sizing: border-box;
  width: calc(100% - 4px);
  max-width: calc(100% - 4px);
  margin: 0 auto;
  overflow-x: hidden;
  overflow-x: clip;
  padding: 4px 0 16px;
  color: var(--k-text);
  font-family: inherit;
}
.k-root *,
.k-root *::before,
.k-root *::after { box-sizing: border-box; }
.k-action {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-width: 0;
  text-align: left;
  color: inherit;
}
.k-action-icon {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  flex: none;
  display: grid;
  place-items: center;
  color: var(--k-accent);
  background: rgba(var(--k-accent-rgb), 0.14);
  border: 1px solid rgba(var(--k-accent-rgb), 0.28);
}
.k-action-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}
.k-action-title {
  font-size: 14px;
  font-weight: 600;
  line-height: 1.2;
  color: inherit;
}
.k-action-desc {
  font-size: 11.5px;
  font-weight: 400;
  line-height: 1.3;
  color: inherit;
  opacity: 0.66;
  white-space: normal;
  overflow-wrap: anywhere;
}
.k-action-danger .k-action-icon {
  color: #f07171;
  background: rgba(240, 113, 113, 0.14);
  border-color: rgba(240, 113, 113, 0.3);
}
.k-tone-amber { --k-accent: #f0a24a; --k-accent-rgb: 240, 162, 74; }
.k-tone-sage { --k-accent: #63d19a; --k-accent-rgb: 99, 209, 154; }
.k-tone-red { --k-accent: #f07171; --k-accent-rgb: 240, 113, 113; }
.k-tone-steel { --k-accent: #9aa8b8; --k-accent-rgb: 154, 168, 184; }
.k-hero {
  position: relative;
  overflow: hidden;
  width: 100%;
  margin: 4px 0 10px;
  padding: 15px 16px 13px;
  border-radius: 14px;
  background:
    radial-gradient(120% 150% at 100% 0%, rgba(var(--k-accent-rgb), 0.22), transparent 55%),
    linear-gradient(150deg, rgba(29, 36, 45, 0.98), rgba(14, 18, 23, 0.99));
  border: 1px solid rgba(var(--k-accent-rgb), 0.34);
  box-shadow: 0 8px 22px rgba(0, 0, 0, 0.32), inset 0 1px 0 rgba(255, 255, 255, 0.06);
}
.k-hero-row { display: flex; align-items: center; gap: 13px; }
.k-hero-icon {
  width: 46px;
  height: 46px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: 13px;
  color: var(--k-accent);
  background: rgba(var(--k-accent-rgb), 0.14);
  border: 1px solid rgba(var(--k-accent-rgb), 0.32);
  box-shadow: inset 0 0 18px rgba(var(--k-accent-rgb), 0.12);
}
.k-hero-copy { flex: 1; min-width: 0; }
.k-conn {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 3px;
  font-size: 10px;
  font-weight: 750;
  letter-spacing: 0.11em;
  text-transform: uppercase;
  color: var(--k-muted);
}
.k-conn-dot { width: 7px; height: 7px; border-radius: 50%; background: #9aa8b8; flex: none; }
.k-conn-online .k-conn-dot { background: #63d19a; box-shadow: 0 0 8px rgba(99, 209, 154, 0.8); }
.k-conn-connecting .k-conn-dot { background: #f0a24a; }
.k-conn-offline .k-conn-dot, .k-conn-auth_error .k-conn-dot { background: #f07171; }
.k-hero-title { font-size: 22px; font-weight: 700; line-height: 1.12; letter-spacing: -0.01em; color: var(--k-text); }
.k-hero-detail { margin-top: 4px; font-size: 13px; line-height: 1.35; color: var(--k-muted); overflow-wrap: anywhere; }
.k-bar { height: 4px; margin-top: 12px; border-radius: 99px; background: rgba(255, 255, 255, 0.1); overflow: hidden; }
.k-bar-fill { display: block; height: 100%; width: 34%; border-radius: inherit; background: var(--k-accent); box-shadow: 0 0 10px rgba(var(--k-accent-rgb), 0.55); animation: k-scan 1.15s ease-in-out infinite; }
.k-meta { display: flex; flex-wrap: wrap; gap: 4px 12px; margin-top: 10px; font-size: 11.5px; line-height: 1.3; color: rgba(232, 241, 250, 0.48); }
.k-meta b { font-weight: 600; color: var(--k-muted); }
.k-spinner { width: 18px; height: 18px; flex: none; border-radius: 50%; border: 2px solid rgba(255, 255, 255, 0.18); border-top-color: var(--k-accent); animation: k-spin 0.7s linear infinite; }
.k-alert { margin: 0 0 10px; padding: 10px 12px; border-radius: 10px; border: 1px solid rgba(240, 113, 113, 0.42); background: rgba(240, 113, 113, 0.12); color: #ffdada; font-size: 12.5px; line-height: 1.4; overflow-wrap: anywhere; }
.k-alert-warn { border-color: rgba(240, 162, 74, 0.4); background: rgba(240, 162, 74, 0.11); color: #ffe5c4; }
.k-alert-ok { border-color: rgba(99, 209, 154, 0.42); background: rgba(99, 209, 154, 0.11); color: #d8f8e8; }
.k-code { display: block; margin-top: 4px; padding: 7px 9px; border-radius: 7px; background: rgba(0, 0, 0, 0.28); border: 1px solid rgba(255, 255, 255, 0.08); font-family: ui-monospace, monospace; font-size: 12px; color: var(--k-text); overflow-wrap: anywhere; user-select: text; }
.k-version { margin: 14px 0 4px; text-align: center; font-size: 10.5px; font-weight: 500; letter-spacing: 0.08em; color: rgba(232, 241, 250, 0.3); user-select: text; }
@keyframes k-spin { to { transform: rotate(360deg); } }
@keyframes k-scan { 0% { transform: translateX(-120%); } 100% { transform: translateX(330%); } }
@media (prefers-reduced-motion: reduce) {
  .k-root *, .k-root *::before, .k-root *::after { animation-duration: 0.001ms !important; animation-iteration-count: 1 !important; transition-duration: 0.001ms !important; }
}
`;

const PRESENCE_LABEL: Record<Status['presence'], string> = {
  ONLINE: 'Online',
  WAKING: 'Waking up',
  SLEEP: 'Sleeping',
  OFFLINE: 'Offline',
};

const CONNECTION_LABEL: Record<ConnectionState, string> = {
  connecting: 'Connecting',
  online: 'Hub connected',
  offline: 'Hub unreachable',
  auth_error: 'Token rejected',
};

function toneFor(status: Status | null, connection: ConnectionState): string {
  if (connection === 'offline' || connection === 'auth_error') return 'red';
  if (!status) return 'amber';
  switch (status.presence) {
    case 'ONLINE':
      return 'sage';
    case 'WAKING':
      return 'amber';
    case 'SLEEP':
      return 'steel';
    default:
      return 'red';
  }
}

function heroDetail(status: Status | null, connection: ConnectionState): string {
  if (!status) {
    return connection === 'offline' ? 'Check the Hub URL and that kytkin-hub is running.' : 'Waiting for the first status update.';
  }
  if (connection === 'offline') return 'Showing the last known state. Retrying automatically.';
  if (status.last_error) return status.last_error;
  if (status.inhibitors && status.inhibitors.length > 0) {
    return `Awake: ${status.inhibitors.map((i) => i.detail || i.kind).join(', ')}`;
  }
  switch (status.presence) {
    case 'ONLINE':
      return status.node_hostname ? `Node ${status.node_hostname}` : 'Machine is awake and reachable.';
    case 'WAKING':
      return 'Wake-on-LAN sent. Waiting for the Node.';
    case 'SLEEP':
      return 'Machine is suspended. Use Wake machine to boot it.';
    default:
      return status.last_seen ? `Last seen ${new Date(status.last_seen).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}` : 'No check-in yet.';
  }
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
  const [selectedService, setSelectedService] = useState<string | null>(null);
  const [copied, setCopied] = useState<string | null>(null);
  const copiedTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [updateBusy, setUpdateBusy] = useState(false);
  const [updateText, setUpdateText] = useState('Check GitHub releases for a newer plugin.');
  const [pluginVersion, setPluginVersion] = useState<string | null>(null);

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
    let cancelled = false;
    getPluginVersion()
      .then((version) => {
        if (!cancelled) setPluginVersion(version);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(
    () => () => {
      if (copiedTimer.current) clearTimeout(copiedTimer.current);
    },
    [],
  );

  useEffect(() => {
    if (!cfg || editing) return;
    setConnection('connecting');
    void refresh(cfg);
    const id = setInterval(() => void refresh(cfg), 2000);
    return () => clearInterval(id);
  }, [cfg, editing, refresh]);

  const run = async (label: string, action: () => Promise<unknown>, done?: () => void) => {
    if (!cfg || busy) return;
    setBusy(label);
    setError(null);
    try {
      await action();
      await refresh(cfg);
      done?.();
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
    const runPower = () => void run(action, () => api(cfg, 'POST', '/api/v1/power', { action }));
    if (action === 'reboot' || action === 'poweroff') {
      const label = action === 'reboot' ? 'Restart' : 'Power off';
      showModal(
        <ConfirmModal
          strTitle={label}
          strDescription={`${label} the managed machine?`}
          strOKButtonText={label}
          strCancelButtonText="Cancel"
          onOK={runPower}
        />,
      );
      return;
    }
    runPower();
  };

  const serviceAction = (svc: ServiceStatus, action: 'start' | 'stop' | 'restart') => {
    if (!cfg) return;
    void run(`${svc.name}:${action}`, () =>
      api(cfg, 'POST', `/api/v1/services/${encodeURIComponent(svc.name)}/${action}`),
    );
  };

  const copyEndpoint = async (label: string, text: string) => {
    try {
      await copyTextFallback(text);
      setError(null);
      setCopied(`${label} copied`);
      if (copiedTimer.current) clearTimeout(copiedTimer.current);
      copiedTimer.current = setTimeout(() => setCopied(null), 2200);
    } catch {
      setError('Clipboard is unavailable');
    }
  };

  const killWolfApps = (svc: ServiceStatus) => {
    if (!cfg) return;
    showModal(
      <ConfirmModal
        strTitle="Kill Wolf apps"
        strDescription="Force-stop all Wolf app containers? Active streams and unsaved game progress will stop."
        strOKButtonText="Kill apps"
        strCancelButtonText="Cancel"
        onOK={() =>
          void run(
            `${svc.name}:kill-apps`,
            () => api(cfg, 'POST', `/api/v1/services/${encodeURIComponent(svc.name)}/kill-apps`),
            () => {
              setError(null);
              setCopied('Wolf apps stopped');
              if (copiedTimer.current) clearTimeout(copiedTimer.current);
              copiedTimer.current = setTimeout(() => setCopied(null), 2200);
            },
          )
        }
      />,
    );
  };

  const launch = () => {
    void launchMoonlight().then((res) => {
      if (!res.ok) setError(res.error ?? 'Could not launch Moonlight');
    });
  };

  const installUpdateAsset = async (url: string, filename: string, version: string) => {
    if (updateBusy) return;
    setUpdateBusy(true);
    setError(null);
    setUpdateText(`Downloading v${version} ZIP…`);
    try {
      const result = await downloadUpdate(url, filename);
      if (!result.ok || !result.path) throw new Error(result.error ?? 'Download failed');
      setUpdateText(`Waiting for Decky Loader confirmation for v${version}…`);
      await installPluginViaLoader(`file://${result.path}`, version, result.sha256 ?? '');
      setUpdateText(`Confirm the Decky Loader prompt to install v${version}`);
    } catch (err) {
      setUpdateText('Update failed');
      setError(err instanceof Error ? err.message : 'Update failed');
    } finally {
      setUpdateBusy(false);
    }
  };

  const checkForUpdates = async () => {
    if (updateBusy) return;
    setUpdateBusy(true);
    setError(null);
    setUpdateText('Checking GitHub releases…');
    try {
      const result = await checkUpdate();
      if (!result.ok) throw new Error(result.error ?? 'Update check failed');
      const current = result.current_version ?? '?';
      if (result.has_update && result.latest_version) {
        const latest = result.latest_version;
        setUpdateText(`v${latest} available (installed v${current})`);
        const assetUrl = result.asset_url;
        const assetName = result.asset_name ?? `kytkin-decky-v${latest}.zip`;
        showModal(
          <ConfirmModal
            strTitle={`Update v${latest} available`}
            strDescription={`Installed v${current}. ${
              assetUrl
                ? `Download and install v${latest}? Decky Loader will ask you to confirm the install.`
                : 'Open the GitHub release page to download the latest ZIP.'
            }`}
            strOKButtonText={assetUrl ? 'Install update' : 'Open release'}
            strCancelButtonText="Later"
            onOK={() => {
              if (assetUrl) void installUpdateAsset(assetUrl, assetName, latest);
              else if (result.html_url) void openUpdatePage(result.html_url);
            }}
          />,
        );
      } else if (result.latest_version) {
        setUpdateText(`Up to date (v${current})`);
      } else {
        setUpdateText(`${result.message ?? 'No release found'} (installed v${current})`);
      }
    } catch (err) {
      setUpdateText('Update check failed');
      setError(err instanceof Error ? err.message : 'Update check failed');
    } finally {
      setUpdateBusy(false);
    }
  };

  if (!cfg || editing || connection === 'auth_error') {
    const authFailed = connection === 'auth_error' && !editing;
    const setupTone = authFailed ? 'red' : 'amber';
    return (
      <div className={`k-root k-tone-${setupTone}`}>
        <style>{STYLES}</style>
        <div className="k-hero">
          <div className="k-hero-row">
            <span className="k-hero-icon">
              <ClutchIcon size={26} />
            </span>
            <div className="k-hero-copy">
              <div className="k-conn k-conn-connecting">Kytkin</div>
              <div className="k-hero-title">{authFailed ? 'Token rejected' : editing ? 'Connection' : 'Connect to Hub'}</div>
              <div className="k-hero-detail">
                {authFailed ? 'Check the access token and Hub URL.' : 'Enter the Kytkin Hub address and access token.'}
              </div>
            </div>
          </div>
        </div>
        <PanelSection title="Hub connection">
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
              <div className="k-alert" role="alert">
                {error}
              </div>
            </PanelSectionRow>
          )}
          <PanelSectionRow>
            <ActionButton
              label="Save connection"
              description="Connect to this Kytkin Hub"
              icon="check"
              onClick={saveConnection}
              disabled={!url.trim() || !token.trim()}
            />
          </PanelSectionRow>
          {cfg && editing && !authFailed && (
            <PanelSectionRow>
              <ActionButton
                label="Cancel"
                icon="close"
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
        {pluginVersion && <div className="k-version">Kytkin v{pluginVersion}</div>}
      </div>
    );
  }

  const isBusy = busy !== null;
  const presence = status?.presence;
  const online = presence === 'ONLINE';
  const canWake = presence === 'SLEEP' || presence === 'OFFLINE' || presence === 'WAKING';
  const selected = selectedService ? status?.services.find((svc) => svc.name === selectedService) : undefined;

  return (
    <div className={`k-root k-tone-${toneFor(status, connection)}`}>
      <style>{STYLES}</style>
      <div className="k-hero" role="status" aria-live="polite">
        <div className="k-hero-row">
          <span className="k-hero-icon">
            <ClutchIcon size={26} />
          </span>
          <div className="k-hero-copy">
            <div className={`k-conn k-conn-${connection}`}>
              <span className="k-conn-dot" aria-hidden="true" />
              {CONNECTION_LABEL[connection]}
            </div>
            <div className="k-hero-title">{status ? PRESENCE_LABEL[status.presence] : CONNECTION_LABEL[connection]}</div>
            <div className="k-hero-detail">{heroDetail(status, connection)}</div>
          </div>
          {isBusy && <span className="k-spinner" aria-hidden="true" />}
        </div>
        {isBusy && (
          <div className="k-bar" aria-hidden="true">
            <span className="k-bar-fill" />
          </div>
        )}
        {status && (
          <div className="k-meta">
            {status.node_hostname && (
              <span>
                <b>Node</b> {status.node_hostname}
              </span>
            )}
            {status.node_mac && (
              <span>
                <b>MAC</b> {status.node_mac}
              </span>
            )}
            {status.last_seen && (
              <span>
                <b>Seen</b>{' '}
                {new Date(status.last_seen).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })}
              </span>
            )}
          </div>
        )}
      </div>

      {connection === 'offline' && (
        <div className="k-alert k-alert-warn" role="status">
          Hub unreachable. Showing the last known state and retrying automatically.
        </div>
      )}
      {error && (
        <div className="k-alert" role="alert">
          {error}
        </div>
      )}

      <PanelSection title="Machine" spinner={isBusy && !busy?.includes(':')}>
        {canWake && (
          <PanelSectionRow>
            <ActionButton
              label="Wake machine"
              description={status?.node_mac ? `Send Wake-on-LAN to ${status.node_mac}` : 'Send Wake-on-LAN'}
              icon="wake"
              onClick={() => power('wake')}
              disabled={isBusy}
            />
          </PanelSectionRow>
        )}
        {online && (
          <>
            <PanelSectionRow>
              <ActionButton
                label="Sleep"
                description="Suspend the managed machine"
                icon="moon"
                onClick={() => power('suspend')}
                disabled={isBusy}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                label="Restart"
                description="Reboot the managed machine"
                icon="restart"
                onClick={() => power('reboot')}
                disabled={isBusy}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                label="Power off"
                description="Shut down the managed machine"
                icon="power"
                danger
                onClick={() => power('poweroff')}
                disabled={isBusy}
              />
            </PanelSectionRow>
          </>
        )}
      </PanelSection>

      <PanelSection title={selected ? selected.title || selected.name : 'Services'}>
        {selected ? (
          <>
            {selected.error && (
              <PanelSectionRow>
                <div className="k-alert" role="alert">
                  {selected.error}
                </div>
              </PanelSectionRow>
            )}
            {copied && (
              <PanelSectionRow>
                <div className="k-alert k-alert-ok" role="status">
                  {copied}
                </div>
              </PanelSectionRow>
            )}
            {selected.endpoints &&
              selected.endpoints.map((ep, index) => {
                const value = ep.value || ep.url || '';
                if (!value) return null;
                return (
                  <PanelSectionRow key={`${ep.label}-${index}`}>
                    <ActionButton
                      label={ep.label}
                      description={`${value} · Press to copy`}
                      icon="copy"
                      onClick={() => void copyEndpoint(ep.label, value)}
                    />
                  </PanelSectionRow>
                );
              })}
            <PanelSectionRow>
              <ActionButton
                label={selected.enabled ? 'Stop' : 'Start'}
                description={selected.enabled ? `Current state: ${selected.state}` : 'Enable and start this service'}
                icon={selected.enabled ? 'close' : 'launch'}
                onClick={() => serviceAction(selected, selected.enabled ? 'stop' : 'start')}
                disabled={isBusy}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                label="Restart"
                description="Restart this service"
                icon="restart"
                onClick={() => serviceAction(selected, 'restart')}
                disabled={isBusy || !selected.enabled}
              />
            </PanelSectionRow>
            {selected.name === 'stream' && (
              <PanelSectionRow>
                <ActionButton
                  label="Kill Wolf apps"
                  description="Force-stop all Wolf app containers"
                  icon="close"
                  danger
                  onClick={() => killWolfApps(selected)}
                  disabled={isBusy || !selected.enabled}
                />
              </PanelSectionRow>
            )}
            <PanelSectionRow>
              <ActionButton
                label="Back"
                description="Return to the service list"
                icon="close"
                onClick={() => {
                  setCopied(null);
                  setSelectedService(null);
                }}
              />
            </PanelSectionRow>
          </>
        ) : status && status.services.length > 0 ? (
          status.services.map((svc) => (
            <PanelSectionRow key={svc.name}>
              <ActionButton
                label={svc.title || svc.name}
                description={`${svc.enabled ? svc.state : 'disabled'}${svc.health ? ` · ${svc.health}` : ''}${svc.description ? ` · ${svc.description}` : ''}`}
                icon={svc.name === 'stream' ? 'stream' : svc.name === 'llm' ? 'chip' : 'settings'}
                onClick={() => {
                  setCopied(null);
                  setSelectedService(svc.name);
                }}
              />
            </PanelSectionRow>
          ))
        ) : (
          <PanelSectionRow>
            <span className="k-meta">No services installed. Install or create one in the web panel.</span>
          </PanelSectionRow>
        )}
      </PanelSection>

      <PanelSection title="Connection">
        <PanelSectionRow>
          <ActionButton
            label="Launch Moonlight"
            description="Open the Moonlight Steam shortcut"
            icon="launch"
            onClick={launch}
            disabled={isBusy}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ActionButton
            label="Connection settings"
            description={cfg.baseUrl}
            icon="settings"
            onClick={() => {
              setUrl(cfg.baseUrl);
              setToken(cfg.token);
              setEditing(true);
            }}
          />
        </PanelSectionRow>
      </PanelSection>

      <PanelSection title="Plugin">
        <PanelSectionRow>
          <ActionButton
            label={updateBusy ? 'Checking for updates…' : 'Check for updates'}
            description={updateText}
            icon="update"
            disabled={updateBusy || isBusy}
            onClick={() => void checkForUpdates()}
          />
        </PanelSectionRow>
      </PanelSection>
      {pluginVersion && <div className="k-version">Kytkin v{pluginVersion}</div>}
    </div>
  );
}

export default definePlugin(() => ({
  name: 'Kytkin',
  titleView: <div>Kytkin</div>,
  content: <Content />,
  icon: <ClutchIcon size={20} />,
}));
