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
  formatTime,
  phaseLabel,
  type ClientConfig,
  type ConnectionState,
  type Override,
  type PowerAction,
  type Status,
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

// Decky's CEF page is https://steamloopback.host, so direct browser fetches
// to the plain-HTTP master are blocked as mixed content. Route REST through
// the thin Python backend instead.
const launchMoonlight = callable<[], MoonlightResult>('launch_moonlight');
const proxyCall = callable<[string, string, string, string, string], ProxyResult>('proxy');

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
  offline: 'Master unreachable',
  auth_error: 'Token rejected',
};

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

  const askGrace = (c: Conflict) => {
    const target =
      c.kind === 'mode' ? (c.mode === 'STREAM' ? 'Stream' : c.mode === 'LLM' ? 'LLM' : 'Desktop') : c.action === 'suspend' ? 'Sleep' : c.action === 'reboot' ? 'Restart' : 'Power off';
    showModal(
      <ConfirmModal
        strTitle={`Switch to ${target} with a 25 s warning`}
        strDescription="The machine stays usable for 25 seconds, then the desktop session closes. Move the mouse or press a key on the machine, or cancel from here, to stop the switch."
        strOKButtonText="Start 25 s warning"
        strCancelButtonText="Keep desktop"
        onOK={() => {
          if (c.kind === 'mode' && c.mode) void actMode(c.mode, 'grace');
          else if (c.kind === 'power' && c.action) void actPower(c.action, 'grace');
        }}
      />,
    );
  };

  const askForce = (label: string, run: () => void) => {
    showModal(
      <ConfirmModal
        strTitle={`Force ${label}`}
        strDescription="This skips the 25 second warning and can interrupt an active session. Unsaved work may be lost."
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

  if (!cfg || editing || connection === 'auth_error') {
    return (
      <PanelSection title="Kytkin connection">
        {connection === 'auth_error' && (
          <PanelSectionRow>
            <Field label="Authentication">
              <span>Token rejected (401)</span>
            </Field>
          </PanelSectionRow>
        )}
        <PanelSectionRow>
          <TextField
            label="Master URL"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            mustBeURL
            placeholder="http://100.64.0.10:8787"
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <TextField label="Access token" value={token} onChange={(e) => setToken(e.target.value)} bIsPassword />
        </PanelSectionRow>
        {error && (
          <PanelSectionRow>
            <Field label="Error">
              <span>{error}</span>
            </Field>
          </PanelSectionRow>
        )}
        <PanelSectionRow>
          <ButtonItem label="Save connection" onClick={saveConnection} disabled={!url.trim() || !token.trim()} />
        </PanelSectionRow>
        {cfg && (
          <PanelSectionRow>
            <ButtonItem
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
    );
  }

  const p = status?.presence;
  const desired = status?.desired_mode;
  const canReturn = p === 'STREAM' || p === 'LLM' || (p === 'WAKING' && (desired === 'STREAM' || desired === 'LLM'));
  const wakingTo = p === 'WAKING' ? desired : null;
  const isBusy = busy !== null;

  let stateDetail = '—';
  if (status) {
    if (p === 'WAKING' && status.phase) stateDetail = phaseLabel(status.phase, status);
    else if (p === 'GRACE_COUNTDOWN' && status.grace_deadline) {
      const sec = Math.max(0, (new Date(status.grace_deadline).getTime() - now) / 1000);
      stateDetail = `${sec.toFixed(1)} s until ${status.grace_target === 'STREAM' ? 'stream' : status.grace_target === 'LLM' ? 'LLM' : status.pending_power ?? 'switch'}`;
    } else if (p === 'MANUAL_HOLD' && status.manual_hold_until) {
      const sec = Math.max(0, Math.ceil((new Date(status.manual_hold_until).getTime() - now) / 1000));
      stateDetail = `Hold for ${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, '0')}`;
    } else {
      stateDetail = `Desired ${status.desired_mode.toLowerCase()} · input ${status.last_input_age_s !== undefined ? Math.round(status.last_input_age_s) + ' s' : '—'} ago${status.last_seen ? ` · seen ${formatTime(status.last_seen)}` : ''}`;
    }
  }

  return (
    <>
      <PanelSection title="Kytkin" spinner={isBusy}>
        <PanelSectionRow>
          <Field label="Machine" description={stateDetail}>
            {status ? PRESENCE_LABEL[status.presence] : CONNECTION_LABEL[connection]}
          </Field>
        </PanelSectionRow>
        {status?.last_error && (
          <PanelSectionRow>
            <Field label="Last error">
              <span>{status.last_error}</span>
            </Field>
          </PanelSectionRow>
        )}
        {connection === 'offline' && (
          <PanelSectionRow>
            <Field label="Connection">
              <span>Master unreachable, retrying</span>
            </Field>
          </PanelSectionRow>
        )}
        {error && (
          <PanelSectionRow>
            <Field label="Error">
              <span>{error}</span>
            </Field>
          </PanelSectionRow>
        )}
        <PanelSectionRow>
          <ButtonItem
            label="Connection settings"
            description={cfg.baseUrl}
            onClick={() => {
              setUrl(cfg.baseUrl);
              setToken(cfg.token);
              setEditing(true);
            }}
          />
        </PanelSectionRow>
      </PanelSection>

      {conflict && (
        <PanelSection title={conflict.kind === 'mode' ? 'Switch blocked' : 'Power action blocked'}>
          <PanelSectionRow>
            <Field label="Reason">
              <span>{conflict.message}</span>
            </Field>
          </PanelSectionRow>
          {(conflict.code === 'desktop_active' || conflict.code === 'session_active') && (
            <PanelSectionRow>
              <ButtonItem
                label="Request switch (25 s warning)"
                onClick={() => askGrace(conflict)}
                disabled={isBusy}
              />
            </PanelSectionRow>
          )}
          <PanelSectionRow>
            <ButtonItem label="Dismiss" onClick={() => setConflict(null)} disabled={isBusy} />
          </PanelSectionRow>
        </PanelSection>
      )}

      <PanelSection title="Actions">
        {p === 'GRACE_COUNTDOWN' && (
          <PanelSectionRow>
            <ButtonItem label="Cancel switch" description="Cancels the countdown and activates manual hold" onClick={() => void cancelGrace()} disabled={isBusy} />
          </PanelSectionRow>
        )}
        {canReturn && (
          <PanelSectionRow>
            <ButtonItem
              label="Return to desktop"
              description="Stop the active session and start the local desktop"
              onClick={() => void actMode('DESKTOP', 'none')}
              disabled={isBusy}
            />
          </PanelSectionRow>
        )}
        <PanelSectionRow>
          <ButtonItem
            label="Start stream"
            description="Wake the machine or switch to Moonlight streaming"
            onClick={() => void actMode('STREAM', 'none')}
            disabled={isBusy || p === 'STREAM' || wakingTo === 'STREAM'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Start LLM"
            description="Use the GPU for the local Strata model"
            onClick={() => void actMode('LLM', 'none')}
            disabled={isBusy || p === 'LLM' || wakingTo === 'LLM'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Sleep"
            description="Suspend the gaming machine"
            onClick={() => void actPower('suspend', 'none')}
            disabled={isBusy || p === 'SLEEP' || wakingTo === 'SLEEP'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Restart"
            description="Reboot the gaming machine"
            onClick={() => void actPower('reboot', 'none')}
            disabled={isBusy || p === 'SLEEP'}
          />
        </PanelSectionRow>
        {p === 'STREAM' && (
          <PanelSectionRow>
            <ButtonItem
              label="Launch Moonlight"
              description={status?.route_hint ? `Address: ${status.route_hint}` : 'Open Moonlight to connect'}
              onClick={() => void launch()}
              disabled={isBusy}
            />
          </PanelSectionRow>
        )}
        {p === 'LLM' && (
          <PanelSectionRow>
            <Field label="OpenAI endpoint" description={`${cfg.baseUrl.replace(/\/+$/, '')}/v1`}>
              <span>{status && status.in_flight_llm > 0 ? `${status.in_flight_llm} in flight` : 'Ready'}</span>
            </Field>
          </PanelSectionRow>
        )}
      </PanelSection>

      <PanelSection title="Override and recovery">
        <PanelSectionRow>
          <ButtonItem
            label="Force desktop"
            description="Skip the warning and return to the desktop"
            onClick={() => askForce('desktop', () => void actMode('DESKTOP', 'hard'))}
            disabled={isBusy || p === 'DESKTOP_ACTIVE' || p === 'DESKTOP_IDLE'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Force stream"
            onClick={() => askForce('stream', () => void actMode('STREAM', 'hard'))}
            disabled={isBusy || p === 'STREAM'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Force LLM"
            onClick={() => askForce('LLM', () => void actMode('LLM', 'hard'))}
            disabled={isBusy || p === 'LLM'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Force sleep"
            onClick={() => askForce('sleep', () => void actPower('suspend', 'hard'))}
            disabled={isBusy || p === 'SLEEP'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Force restart"
            onClick={() => askForce('restart', () => void actPower('reboot', 'hard'))}
            disabled={isBusy || p === 'SLEEP'}
          />
        </PanelSectionRow>
        <PanelSectionRow>
          <ButtonItem
            label="Force power off"
            onClick={() => askForce('power off', () => void actPower('poweroff', 'hard'))}
            disabled={isBusy}
          />
        </PanelSectionRow>
      </PanelSection>
    </>
  );
}

function KytkinIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" aria-hidden="true">
      <circle cx="12" cy="12" r="8.6" strokeWidth="1.9" strokeDasharray="6.5 2.5" />
      <circle cx="12" cy="12" r="3" strokeWidth="1.4" />
      <circle cx="12" cy="12" r="1" fill="currentColor" stroke="none" />
      <circle cx="12" cy="7.4" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="12" cy="16.6" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="7.4" cy="12" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="16.6" cy="12" r="0.9" fill="currentColor" stroke="none" />
    </svg>
  );
}

export default definePlugin(() => ({
  name: 'Kytkin',
  titleView: <div>Kytkin</div>,
  content: <KytkinDeckyApp />,
  icon: <KytkinIcon />,
}));
