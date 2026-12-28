import { useEffect, useState } from 'react';
import { callable, definePlugin } from '@decky/api';
import {
  ButtonItem,
  ConfirmModal,
  Field,
  PanelSection,
  PanelSectionRow,
  TextField,
  showModal,
} from '@decky/ui';
import {
  PRESENCE_LABEL,
  formatRemaining,
  formatTime,
  phaseLabel,
  targetLabel,
  toneFor,
  type ClientConfig,
  type ConnectionState,
  type Override,
  type PowerAction,
  type Status,
  type Tone,
} from '@kytkin/core/client';

const STORAGE_KEY = 'kytkin.config.v1';

interface MoonlightResult {
  ok: boolean;
  error?: string;
}

interface ProxyResult {
  ok: boolean;
  status?: number;
  body?: string;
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
  error?: string;
}

// Decky's CEF page is https://steamloopback.host, so direct browser fetches
// to the plain-HTTP master are blocked as mixed content. Route REST through
// the thin Python backend instead.
const launchMoonlight = callable<[], MoonlightResult>('launch_moonlight');
const proxyCall = callable<[string, string, string, string, string], ProxyResult>('proxy');
const checkUpdate = callable<[], UpdateResult>('check_update');
const downloadUpdate = callable<[string, string], DownloadResult>('download_update');
const openUpdatePage = callable<[string], MoonlightResult>('open_update_page');

class DeckyApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'DeckyApiError';
    this.status = status;
    this.code = code;
  }
}

async function apiRequest(cfg: ClientConfig, method: string, path: string, body?: unknown): Promise<unknown> {
  const res = await proxyCall(method, cfg.baseUrl, cfg.token, path, body === undefined ? '' : JSON.stringify(body));
  if (!res.ok) throw new DeckyApiError(0, 'network', res.error ?? 'Master unreachable');
  const status = res.status ?? 0;
  const text = res.body ?? '';
  if (status < 200 || status >= 300) {
    let code = 'error';
    let message = text.trim() || `Request failed (HTTP ${status})`;
    try {
      const data = JSON.parse(text) as { code?: string; message?: string };
      if (typeof data.code === 'string') code = data.code;
      if (typeof data.message === 'string') message = data.message;
    } catch {
      // not JSON
    }
    throw new DeckyApiError(status, code, message);
  }
  return text ? JSON.parse(text) : null;
}

interface Conflict {
  kind: 'mode' | 'power';
  mode?: 'DESKTOP' | 'STREAM' | 'LLM';
  action?: PowerAction;
  code: string;
  message: string;
  presence: string;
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
    // ignore broken stored config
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

const CONNECTION_LABEL: Record<ConnectionState, string> = {
  connecting: 'Connecting',
  online: 'Online',
  offline: 'Unreachable',
  auth_error: 'Token rejected',
};

type IconName =
  | 'clutch'
  | 'stream'
  | 'monitor'
  | 'launch'
  | 'moon'
  | 'restart'
  | 'power'
  | 'wake'
  | 'settings'
  | 'warn'
  | 'close'
  | 'shield'
  | 'check'
  | 'chip'
  | 'update';

function Icon({ name, size = 22 }: { name: IconName; size?: number }) {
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
    case 'clutch':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="8.6" strokeWidth="1.9" strokeDasharray="6.5 2.5" />
          <circle cx="12" cy="12" r="3" strokeWidth="1.4" />
          <circle cx="12" cy="12" r="1" fill="currentColor" stroke="none" />
          <circle cx="12" cy="7.4" r="0.8" fill="currentColor" stroke="none" />
          <circle cx="12" cy="16.6" r="0.8" fill="currentColor" stroke="none" />
          <circle cx="7.4" cy="12" r="0.8" fill="currentColor" stroke="none" />
          <circle cx="16.6" cy="12" r="0.8" fill="currentColor" stroke="none" />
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
    case 'monitor':
      return (
        <svg {...common}>
          <rect x="3" y="4" width="18" height="12" rx="2.2" />
          <path d="M8 20h8M12 16v4" />
        </svg>
      );
    case 'launch':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="9" />
          <path d="m10 8 6 4-6 4z" fill="currentColor" stroke="none" />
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
    case 'wake':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="4.2" />
          <path d="M12 2.5v2.2M12 19.3v2.2M2.5 12h2.2M19.3 12h2.2M5.3 5.3l1.6 1.6M17.1 17.1l1.6 1.6M18.7 5.3l-1.6 1.6M6.9 17.1l-1.6 1.6" />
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
    case 'warn':
      return (
        <svg {...common}>
          <path d="m12 3 9 16H3L12 3Z" />
          <path d="M12 9v5" />
          <circle cx="12" cy="17" r="0.9" fill="currentColor" stroke="none" />
        </svg>
      );
    case 'close':
      return (
        <svg {...common}>
          <path d="m6 6 12 12M18 6 6 18" />
        </svg>
      );
    case 'shield':
      return (
        <svg {...common}>
          <path d="M12 3 5 6v5c0 4.4 2.8 8.4 7 10 4.2-1.6 7-5.6 7-10V6l-7-3Z" />
          <path d="m9 12 2 2 4-4" />
        </svg>
      );
    case 'check':
      return (
        <svg {...common}>
          <path d="m5 12.5 4.5 4.5L19 7" />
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
    case 'update':
      return (
        <svg {...common}>
          <path d="M20 12a8 8 0 0 1-14.2 4.9M4 12a8 8 0 0 1 14.2-4.9" />
          <path d="M20 4v5h-5M4 20v-5h5" />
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
.k-root *::after {
  box-sizing: border-box;
}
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
.k-tone-teal { --k-accent: #55c2d1; --k-accent-rgb: 85, 194, 209; }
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
.k-hero-row {
  display: flex;
  align-items: center;
  gap: 13px;
}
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
.k-hero-copy {
  flex: 1;
  min-width: 0;
}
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
.k-conn-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #9aa8b8;
  flex: none;
}
.k-conn-online .k-conn-dot { background: #63d19a; box-shadow: 0 0 8px rgba(99, 209, 154, 0.8); }
.k-conn-connecting .k-conn-dot { background: #f0a24a; }
.k-conn-offline .k-conn-dot,
.k-conn-auth_error .k-conn-dot { background: #f07171; }
.k-hero-title {
  font-size: 22px;
  font-weight: 700;
  line-height: 1.12;
  letter-spacing: -0.01em;
  color: var(--k-text);
}
.k-hero-detail {
  margin-top: 4px;
  font-size: 13px;
  line-height: 1.35;
  color: var(--k-muted);
  overflow-wrap: anywhere;
}
.k-hero-count {
  flex: none;
  font-size: 27px;
  font-weight: 700;
  line-height: 1;
  font-variant-numeric: tabular-nums;
  color: var(--k-accent);
}
.k-hero-count small {
  margin-left: 1px;
  font-size: 13px;
  font-weight: 600;
  color: var(--k-muted);
}
.k-bar {
  height: 4px;
  margin-top: 12px;
  border-radius: 99px;
  background: rgba(255, 255, 255, 0.1);
  overflow: hidden;
}
.k-bar-fill {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--k-accent);
  box-shadow: 0 0 10px rgba(var(--k-accent-rgb), 0.55);
  transition: width 0.25s linear;
}
.k-bar-indeterminate .k-bar-fill {
  width: 34%;
  animation: k-scan 1.15s ease-in-out infinite;
}
.k-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  margin-top: 10px;
  font-size: 11.5px;
  line-height: 1.3;
  color: rgba(232, 241, 250, 0.48);
}
.k-meta b {
  font-weight: 600;
  color: var(--k-muted);
}
.k-spinner {
  width: 18px;
  height: 18px;
  flex: none;
  border-radius: 50%;
  border: 2px solid rgba(255, 255, 255, 0.18);
  border-top-color: var(--k-accent);
  animation: k-spin 0.7s linear infinite;
}
.k-alert {
  margin: 0 0 10px;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid rgba(240, 113, 113, 0.42);
  background: rgba(240, 113, 113, 0.12);
  color: #ffdada;
  font-size: 12.5px;
  line-height: 1.4;
  overflow-wrap: anywhere;
}
.k-alert-warn {
  border-color: rgba(240, 162, 74, 0.4);
  background: rgba(240, 162, 74, 0.11);
  color: #ffe5c4;
}
.k-code {
  display: block;
  margin-top: 4px;
  padding: 7px 9px;
  border-radius: 7px;
  background: rgba(0, 0, 0, 0.28);
  border: 1px solid rgba(255, 255, 255, 0.08);
  font-family: ui-monospace, monospace;
  font-size: 12px;
  color: var(--k-text);
  overflow-wrap: anywhere;
  user-select: text;
}
@keyframes k-spin { to { transform: rotate(360deg); } }
@keyframes k-scan {
  0% { transform: translateX(-120%); }
  100% { transform: translateX(330%); }
}
@media (prefers-reduced-motion: reduce) {
  .k-root *, .k-root *::before, .k-root *::after {
    animation-duration: 0.001ms !important;
    animation-iteration-count: 1 !important;
    transition-duration: 0.001ms !important;
  }
}
`;

function StatusHero({
  status,
  connection,
  busy,
  now,
}: {
  status: Status | null;
  connection: ConnectionState;
  busy: boolean;
  now: number;
}) {
  const p = status?.presence;
  const isGrace = p === 'GRACE_COUNTDOWN';
  const isWaking = p === 'WAKING';
  let graceFraction = 0;
  let countdown: string | null = null;
  let detail = status ? '' : 'Waiting for the master';

  if (status) {
    if (isGrace && status.grace_deadline) {
      const deadline = new Date(status.grace_deadline).getTime();
      const remaining = Math.max(0, deadline - now);
      const total = Math.max(1, (status.grace_total_s ?? 5) * 1000);
      graceFraction = Math.min(1, Math.max(0, remaining / total));
      countdown = (remaining / 1000).toFixed(1);
      detail = `Switching to ${targetLabel(status)}`;
    } else if (p === 'MANUAL_HOLD' && status.manual_hold_until) {
      const remaining = new Date(status.manual_hold_until).getTime() - now;
      detail = `Hold active · ${formatRemaining(remaining)} remaining`;
    } else if (isWaking) {
      detail = status.phase ? phaseLabel(status.phase, status) : 'Working on it';
    } else if (p === 'OFFLINE') {
      detail = status.last_error || 'No check-in from the gaming PC';
    } else if (p === 'ERROR') {
      detail = status.last_error || 'The last transition failed';
    } else if (p === 'STREAM') {
      detail = status.route_hint ? `Ready for Moonlight · ${status.route_hint}` : 'Wolf is ready for Moonlight';
    } else if (p === 'LLM') {
      detail =
        status.in_flight_llm > 0
          ? `${status.in_flight_llm} request${status.in_flight_llm === 1 ? '' : 's'} in flight`
          : 'Strata is ready';
    } else {
      const age = status.last_input_age_s !== undefined ? `${Math.round(status.last_input_age_s)} s input` : '';
      detail = `Desired ${status.desired_mode.toLowerCase()}${age ? ` · ${age}` : ''}`;
    }
  }

  const icon: IconName =
    p === 'STREAM'
      ? 'stream'
      : p === 'LLM'
        ? 'chip'
        : p === 'SLEEP'
          ? 'moon'
          : p === 'GRACE_COUNTDOWN'
            ? 'warn'
            : p === 'MANUAL_HOLD'
              ? 'shield'
              : p === 'OFFLINE' || p === 'ERROR'
                ? 'warn'
                : p === 'WAKING'
                  ? 'restart'
                  : 'monitor';

  return (
    <div className="k-hero" role="status" aria-live="polite">
      <div className="k-hero-row">
        <span className="k-hero-icon">
          <Icon name={icon} size={25} />
        </span>
        <div className="k-hero-copy">
          <div className={`k-conn k-conn-${connection}`}>
            <span className="k-conn-dot" aria-hidden="true" />
            Kytkin · {busy ? 'Working' : CONNECTION_LABEL[connection]}
          </div>
          <div className="k-hero-title">{status ? PRESENCE_LABEL[status.presence] : CONNECTION_LABEL[connection]}</div>
          <div className="k-hero-detail">{detail}</div>
        </div>
        {countdown && (
          <div className="k-hero-count">
            {countdown}
            <small>s</small>
          </div>
        )}
        {busy && !countdown && <span className="k-spinner" aria-hidden="true" />}
      </div>
      {(isGrace || isWaking) && (
        <div className={`k-bar ${isWaking && !isGrace ? 'k-bar-indeterminate' : ''}`} aria-hidden="true">
          <span
            className="k-bar-fill"
            style={isGrace ? { width: `${Math.round(graceFraction * 100)}%` } : undefined}
          />
        </div>
      )}
      {status && (
        <div className="k-meta">
          <span>
            <b>Mode</b> {status.desired_mode}
          </span>
          {status.last_input_age_s !== undefined && (
            <span>
              <b>Input</b> {Math.round(status.last_input_age_s)} s
            </span>
          )}
          {status.last_seen && (
            <span>
              <b>Seen</b> {formatTime(status.last_seen)}
            </span>
          )}
        </div>
      )}
    </div>
  );
}

function KytkinDeckyApp() {
  const [cfg, setCfg] = useState<ClientConfig | null>(() => loadConfig());
  const [editing, setEditing] = useState(false);
  const [url, setUrl] = useState(() => loadConfig()?.baseUrl ?? '');
  const [token, setToken] = useState(() => loadConfig()?.token ?? '');
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [status, setStatus] = useState<Status | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [conflict, setConflict] = useState<Conflict | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [recoveryOpen, setRecoveryOpen] = useState(false);
  const [updateBusy, setUpdateBusy] = useState(false);
  const [updateText, setUpdateText] = useState('Check GitHub for the latest Decky release');

  useEffect(() => {
    if (!cfg) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    setStatus(null);
    setConflict(null);
    setError(null);
    setConnection('connecting');

    const poll = async () => {
      try {
        const next = (await apiRequest(cfg, 'GET', '/api/v1/status')) as Status;
        if (stopped) return;
        setStatus(next);
        setConnection('online');
      } catch (e) {
        if (stopped) return;
        if (e instanceof DeckyApiError && e.status === 401) {
          setConnection('auth_error');
          return;
        }
        setConnection('offline');
      }
      if (!stopped) timer = setTimeout(() => void poll(), 1000);
    };
    void poll();
    return () => {
      stopped = true;
      if (timer) clearTimeout(timer);
    };
  }, [cfg]);

  useEffect(() => {
    const p = status?.presence;
    if (p === 'GRACE_COUNTDOWN' || p === 'MANUAL_HOLD' || p === 'WAKING') {
      const id = setInterval(() => setNow(Date.now()), 250);
      setNow(Date.now());
      return () => clearInterval(id);
    }
    setNow(Date.now());
    return undefined;
  }, [status?.presence]);

  useEffect(() => {
    if (!conflict || !status) return;
    if (conflict.presence && conflict.presence !== status.presence) setConflict(null);
  }, [status, conflict]);

  const handleError = (e: unknown, override: Override, action?: Omit<Conflict, 'code' | 'message' | 'presence'>) => {
    if (e instanceof DeckyApiError) {
      if (e.status === 401) {
        setConnection('auth_error');
        return;
      }
      if (e.status === 409 && action) {
        if (override === 'none') {
          setConflict({ ...action, code: e.code, message: e.message, presence: status?.presence ?? '' });
        } else {
          setError(e.message);
        }
        return;
      }
      setError(e.message);
      return;
    }
    setError(e instanceof Error ? e.message : 'Unexpected error');
  };

  const actMode = async (mode: 'DESKTOP' | 'STREAM' | 'LLM', override: Override) => {
    if (!cfg || busy) return;
    setBusy(`mode:${mode}:${override}`);
    setError(null);
    try {
      const next = (await apiRequest(cfg, 'POST', '/api/v1/mode', {
        mode,
        override,
        ...(override === 'none' ? {} : { reason: 'requested from Decky' }),
      })) as Status;
      setStatus(next);
      setConnection('online');
      setConflict(null);
    } catch (e) {
      handleError(e, override, { kind: 'mode', mode });
    } finally {
      setBusy(null);
    }
  };

  const actPower = async (action: PowerAction, override: Override) => {
    if (!cfg || busy) return;
    setBusy(`power:${action}:${override}`);
    setError(null);
    try {
      const next = (await apiRequest(cfg, 'POST', '/api/v1/power', {
        action,
        override,
        ...(override === 'none' ? {} : { reason: 'requested from Decky' }),
      })) as Status;
      setStatus(next);
      setConnection('online');
      setConflict(null);
    } catch (e) {
      handleError(e, override, { kind: 'power', action });
    } finally {
      setBusy(null);
    }
  };

  const cancelGrace = async () => {
    if (!cfg || busy) return;
    setBusy('cancel');
    setError(null);
    try {
      const next = (await apiRequest(cfg, 'POST', '/api/v1/override/cancel')) as Status;
      setStatus(next);
      setConnection('online');
    } catch (e) {
      handleError(e, 'none');
    } finally {
      setBusy(null);
    }
  };

  const saveConnection = () => {
    const baseUrl = url.trim().replace(/\/+$/, '');
    const nextToken = token.trim();
    if (!/^https?:\/\/\S+$/i.test(baseUrl) || !nextToken) {
      setError('Enter a full http(s) URL and the access token.');
      return;
    }
    const next = { baseUrl, token: nextToken };
    storeConfig(next);
    setCfg(next);
    setEditing(false);
    setError(null);
  };

  const requestGrace = (c: Conflict) => {
    if (c.kind === 'mode' && c.mode) void actMode(c.mode, 'grace');
    else if (c.kind === 'power' && c.action) void actPower(c.action, 'grace');
  };

  const askForce = (label: string, run: () => void) => {
    showModal(
      <ConfirmModal
        strTitle={`Force ${label}?`}
        strDescription="This skips the warning and can interrupt an active session. Unsaved work may be lost."
        strOKButtonText={`Force ${label}`}
        strCancelButtonText="Cancel"
        bDestructiveWarning
        onOK={run}
      />,
    );
  };

  const launch = async () => {
    try {
      const result = await launchMoonlight();
      if (!result.ok) setError(result.error ?? 'Could not launch Moonlight');
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not launch Moonlight');
    }
  };

  const openRelease = async (url: string) => {
    try {
      const result = await openUpdatePage(url);
      if (!result.ok) setError(result.error ?? 'Could not open the GitHub release page');
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not open the GitHub release page');
    }
  };

  const downloadUpdateAsset = async (url: string, filename: string) => {
    if (updateBusy) return;
    setUpdateBusy(true);
    setError(null);
    try {
      const result = await downloadUpdate(url, filename);
      if (!result.ok) {
        setUpdateText('Update download failed');
        setError(result.error ?? 'Update download failed');
        return;
      }
      const path = result.path ?? filename;
      setUpdateText(`Downloaded ${result.name ?? filename} to ${path}`);
      showModal(
        <ConfirmModal
          strTitle="Update downloaded"
          strDescription={`Saved to ${path}. Install it from Decky Loader → Developer → Install from ZIP.`}
          strOKButtonText="OK"
          bAlertDialog
          onOK={() => undefined}
        />,
      );
    } catch (e) {
      const message = e instanceof Error ? e.message : 'Update download failed';
      setUpdateText('Update download failed');
      setError(message);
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
      if (!result.ok) {
        setUpdateText('Update check failed');
        setError(result.error ?? 'Update check failed');
        return;
      }
      const current = result.current_version ?? '?';
      if (result.has_update && result.latest_version) {
        const latest = result.latest_version;
        setUpdateText(`v${latest} available · installed v${current}`);
        const assetUrl = result.asset_url;
        const assetName = result.asset_name ?? `kytkin-decky-v${latest}.zip`;
        showModal(
          <ConfirmModal
            strTitle={`Update v${latest} available`}
            strDescription={`Installed v${current}. ${assetUrl ? `Download ${assetName} to ~/Downloads and install it from Decky Loader → Developer → Install from ZIP.` : 'Open the GitHub release page to download the latest ZIP.'}`}
            strOKButtonText={assetUrl ? 'Download ZIP' : 'Open release'}
            strCancelButtonText="Later"
            onOK={() => {
              if (assetUrl) void downloadUpdateAsset(assetUrl, assetName);
              else if (result.html_url) void openRelease(result.html_url);
            }}
          />,
        );
      } else if (result.latest_version) {
        setUpdateText(`Up to date · installed v${current}, latest v${result.latest_version}`);
      } else {
        setUpdateText(`${result.message ?? 'No Decky release found'} · installed v${current}`);
      }
    } catch (e) {
      setUpdateText('Update check failed');
      setError(e instanceof Error ? e.message : 'Update check failed');
    } finally {
      setUpdateBusy(false);
    }
  };

  if (!cfg || editing || connection === 'auth_error') {
    const authFailed = connection === 'auth_error' && !editing;
    const setupTone: Tone = authFailed ? 'red' : 'amber';
    return (
      <>
        <style>{STYLES}</style>
        <div className={`k-root k-tone-${setupTone}`}>
          <div className="k-hero">
            <div className="k-hero-row">
              <span className="k-hero-icon">
                <Icon name={authFailed ? 'warn' : 'clutch'} size={25} />
              </span>
              <div className="k-hero-copy">
                <div className="k-conn k-conn-connecting">Kytkin</div>
                <div className="k-hero-title">{authFailed ? 'Token rejected' : editing ? 'Connection' : 'Connect to master'}</div>
                <div className="k-hero-detail">
                  {authFailed ? 'Check the access token and master URL.' : 'Enter your Kytkin master address and access token.'}
                </div>
              </div>
            </div>
          </div>
          <PanelSection title="Master connection">
            <PanelSectionRow>
              <TextField
                label="Master URL"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                mustBeURL
                placeholder="http://100.64.0.10:8788"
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
                description="Connect to this Kytkin master"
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
        </div>
      </>
    );
  }

  const p = status?.presence;
  const desired = status?.desired_mode;
  const canReturn = p === 'STREAM' || p === 'LLM' || (p === 'WAKING' && (desired === 'STREAM' || desired === 'LLM'));
  const canWake = p === 'SLEEP' || p === 'OFFLINE';
  const wakingTo = p === 'WAKING' ? desired : null;
  const isBusy = busy !== null;
  const isGrace = p === 'GRACE_COUNTDOWN';
  const streamActive = p === 'STREAM';
  const streamDisabled = isBusy || streamActive || wakingTo === 'STREAM';
  const llmDisabled = isBusy || p === 'LLM' || wakingTo === 'LLM';
  const sleepDisabled = isBusy || p === 'SLEEP' || p === 'OFFLINE' || wakingTo === 'SLEEP';
  const powerDisabled = isBusy || p === 'SLEEP' || p === 'OFFLINE';

  return (
    <div className={`k-root k-tone-${status ? toneFor(status.presence) : 'amber'}`}>
      <style>{STYLES}</style>
      <StatusHero status={status} connection={connection} busy={isBusy} now={now} />

      {connection === 'offline' && (
        <div className="k-alert k-alert-warn" role="status">
          Master unreachable. Showing the last known state; retrying automatically.
        </div>
      )}
      {status?.last_error && status.presence !== 'OFFLINE' && status.presence !== 'ERROR' && (
        <div className="k-alert k-alert-warn" role="alert">
          Last transition error: {status.last_error}
        </div>
      )}
      {error && (
        <div className="k-alert" role="alert">
          {error}
        </div>
      )}

      {conflict && (
        <>
          <div className="k-alert k-alert-warn" role="alert">
            <strong>{conflict.kind === 'mode' ? 'Switch blocked' : 'Power action blocked'}</strong> — {conflict.message}
          </div>
          <PanelSection title="Needs confirmation">
            {(conflict.code === 'desktop_active' || conflict.code === 'session_active') && (
              <PanelSectionRow>
                <ActionButton
                  label="Switch with warning"
                  description="Short cancel countdown; stop it on the PC or from the countdown card"
                  icon="warn"
                  onClick={() => requestGrace(conflict)}
                  disabled={isBusy}
                />
              </PanelSectionRow>
            )}
            <PanelSectionRow>
              <ActionButton label="Dismiss" icon="close" onClick={() => setConflict(null)} disabled={isBusy} />
            </PanelSectionRow>
          </PanelSection>
        </>
      )}

      <PanelSection title="Stream" spinner={isBusy && (busy?.startsWith('mode:') ?? false)}>
        {isGrace && (
          <PanelSectionRow>
            <ActionButton
              label="Cancel switch"
              description="Stop the countdown and activate manual hold"
              icon="close"
              onClick={() => void cancelGrace()}
              disabled={isBusy}
            />
          </PanelSectionRow>
        )}
        {canReturn && (
          <PanelSectionRow>
            <ActionButton
              label="Return to desktop"
              description={streamActive ? 'Or hold Esc / Select for 3 s on the gaming PC' : 'Stop the active session and restore the desktop'}
              icon="monitor"
              onClick={() => void actMode('DESKTOP', 'none')}
              disabled={isBusy}
            />
          </PanelSectionRow>
        )}
        {streamActive ? (
          <PanelSectionRow>
            <ActionButton
              label="Launch Moonlight"
              description={status?.route_hint ? `Connect to ${status.route_hint}` : 'Open Moonlight to connect'}
              icon="launch"
              onClick={() => void launch()}
              disabled={isBusy}
            />
          </PanelSectionRow>
        ) : (
          <PanelSectionRow>
            <ActionButton
              label="Start stream"
              description="Wake or switch the gaming PC to Wolf streaming"
              icon="stream"
              onClick={() => void actMode('STREAM', 'none')}
              disabled={streamDisabled}
            />
          </PanelSectionRow>
        )}
      </PanelSection>

      <PanelSection title="Machine">
        {canWake && (
          <PanelSectionRow>
            <ActionButton
              label="Wake machine"
              description="Send Wake-on-LAN and boot to the desktop"
              icon="wake"
              onClick={() => void actMode('DESKTOP', 'none')}
              disabled={isBusy}
            />
          </PanelSectionRow>
        )}
        <PanelSectionRow>
          <ActionButton
            label="Sleep"
            description="Suspend the gaming machine"
            icon="moon"
            onClick={() => void actPower('suspend', 'none')}
            disabled={sleepDisabled}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ActionButton
            label="Restart"
            description="Reboot the gaming machine"
            icon="restart"
            onClick={() => void actPower('reboot', 'none')}
            disabled={powerDisabled}
          />
        </PanelSectionRow>
      </PanelSection>

      {p === 'LLM' && status && (
        <PanelSection title="LLM endpoint">
          <PanelSectionRow>
            <Field
              label={status.in_flight_llm > 0 ? `${status.in_flight_llm} requests in flight` : 'OpenAI-compatible endpoint'}
              description="Optional Strata add-on"
            >
              <code className="k-code">{cfg.baseUrl.replace(/\/+$/, '')}/v1</code>
            </Field>
          </PanelSectionRow>
        </PanelSection>
      )}

      <PanelSection title="Connection">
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
            disabled={updateBusy}
            onClick={() => void checkForUpdates()}
          />
        </PanelSectionRow>
      </PanelSection>

      <PanelSection title="Recovery">
        <PanelSectionRow>
          <ActionButton
            label={recoveryOpen ? 'Hide force actions' : 'Force actions'}
            description="Overrides that interrupt the active session"
            icon="shield"
            onClick={() => setRecoveryOpen((v) => !v)}
          />
        </PanelSectionRow>
        {recoveryOpen && (
          <>
            <PanelSectionRow>
              <ActionButton
                danger
                label="Force desktop"
                icon="monitor"
                disabled={isBusy || p === 'DESKTOP_ACTIVE' || p === 'DESKTOP_IDLE'}
                onClick={() => askForce('desktop', () => void actMode('DESKTOP', 'hard'))}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                danger
                label="Force stream"
                icon="stream"
                disabled={isBusy || p === 'STREAM'}
                onClick={() => askForce('stream', () => void actMode('STREAM', 'hard'))}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                label="Start LLM"
                description="Optional Strata add-on"
                icon="chip"
                disabled={llmDisabled}
                onClick={() => void actMode('LLM', 'none')}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                danger
                label="Force LLM"
                icon="chip"
                disabled={isBusy || p === 'LLM'}
                onClick={() => askForce('LLM', () => void actMode('LLM', 'hard'))}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                danger
                label="Force sleep"
                icon="moon"
                disabled={isBusy || p === 'SLEEP'}
                onClick={() => askForce('sleep', () => void actPower('suspend', 'hard'))}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                danger
                label="Force restart"
                icon="restart"
                disabled={isBusy || p === 'SLEEP'}
                onClick={() => askForce('restart', () => void actPower('reboot', 'hard'))}
              />
            </PanelSectionRow>
            <PanelSectionRow>
              <ActionButton
                danger
                label="Force power off"
                icon="power"
                disabled={isBusy}
                onClick={() => askForce('power off', () => void actPower('poweroff', 'hard'))}
              />
            </PanelSectionRow>
          </>
        )}
      </PanelSection>
    </div>
  );
}

function KytkinIcon() {
  return <Icon name="clutch" size={20} />;
}

export default definePlugin(() => ({
  name: 'Kytkin',
  titleView: <div>Kytkin</div>,
  content: <KytkinDeckyApp />,
  icon: <KytkinIcon />,
}));
