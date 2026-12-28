import { useEffect, useMemo, useRef, useState } from 'react';
import { ApiClient, ApiError } from './api';
import { Instrument } from './Instrument';
import {
  ConflictPanel,
  GraceCard,
  HoldPanel,
  LLMPanel,
  RecoveryPanel,
  StreamPanel,
  Timeline,
  type Conflict,
} from './panels';
import { Setup } from './Setup';
import type { ClientConfig, ConnectionState, Override, PowerAction, Status, TimelineEntry } from './types';
import { formatTime } from './util';
import type { PlatformAdapter } from './platform';

const STORAGE_KEY = 'kytkin.config.v1';

function loadConfig(sameOrigin: boolean): ClientConfig | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const data = JSON.parse(raw) as Partial<ClientConfig>;
    if (typeof data.token === 'string' && data.token && (sameOrigin || (typeof data.baseUrl === 'string' && data.baseUrl))) {
      return { baseUrl: sameOrigin ? window.location.origin : (data.baseUrl as string), token: data.token };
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
    // storage can be unavailable in private windows
  }
}

const CONN_LABEL: Record<ConnectionState, string> = {
  connecting: 'Connecting',
  online: 'Online',
  offline: 'Offline',
  auth_error: 'Auth error',
};

export interface KytkinAppProps {
  adapter: PlatformAdapter;
  embedded?: boolean;
  initialConfig?: ClientConfig | null;
}

export function KytkinApp({ adapter, embedded = false, initialConfig = null }: KytkinAppProps) {
  const sameOrigin = adapter.sameOrigin === true;
  const fixedUrl = sameOrigin ? window.location.origin : undefined;
  const [cfg, setCfg] = useState<ClientConfig | null>(() => initialConfig ?? loadConfig(sameOrigin));
  const [editing, setEditing] = useState(false);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [status, setStatus] = useState<Status | null>(null);
  const [timeline, setTimeline] = useState<TimelineEntry[]>([]);
  const [conflict, setConflict] = useState<Conflict | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const client = useMemo(() => (cfg ? new ApiClient(cfg) : null), [cfg]);

  useEffect(() => {
    if (!client) return;
    setStatus(null);
    setTimeline([]);
    setConflict(null);
    setActionError(null);
    setConnection('connecting');
    return client.subscribe({
      onStatus: (next) => setStatus(next),
      onHistory: (entries) => setTimeline(entries.slice(-50)),
      onTimeline: (entry) =>
        setTimeline((prev) => {
          if (prev.some((e) => e.id === entry.id)) return prev;
          return [...prev, entry].slice(-50);
        }),
      onConnection: (state) => setConnection(state),
    });
  }, [client]);

  useEffect(() => {
    const p = status?.presence;
    if (!p) return;
    if (p === 'GRACE_COUNTDOWN' || p === 'MANUAL_HOLD' || p === 'WAKING') {
      const id = setInterval(() => setNow(Date.now()), 100);
      setNow(Date.now());
      return () => clearInterval(id);
    }
    setNow(Date.now());
    return undefined;
  }, [status?.presence]);

  useEffect(() => {
    if (!conflict || !status) return;
    if (conflict.presence && conflict.presence !== status.presence) {
      setConflict(null);
    }
  }, [status, conflict]);

  useEffect(
    () => () => {
      if (noticeTimer.current) clearTimeout(noticeTimer.current);
    },
    [],
  );

  const showNotice = (text: string) => {
    setNotice(text);
    if (noticeTimer.current) clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(null), 2200);
  };

  const handleError = (e: unknown, override: Override, action?: Omit<Conflict, 'code' | 'message' | 'presence'>) => {
    if (e instanceof ApiError) {
      if (e.status === 401) {
        setConnection('auth_error');
        return;
      }
      if (e.status === 409 && action) {
        if (override === 'none') {
          setConflict({ ...action, code: e.code, message: e.message, presence: status?.presence ?? '' });
        } else {
          setConflict((prev) => (prev ? { ...prev, code: e.code, message: e.message, presence: status?.presence ?? prev.presence } : prev));
          setActionError(e.message);
        }
        return;
      }
      setActionError(e.message);
      return;
    }
    setActionError(e instanceof Error ? e.message : 'Unexpected error');
  };

  const actMode = async (mode: 'DESKTOP' | 'STREAM' | 'LLM', override: Override, reason?: string) => {
    if (!client || busy) return;
    setBusy(`mode:${mode}:${override}`);
    setActionError(null);
    try {
      await client.requestMode(mode, override, reason);
      setConflict(null);
    } catch (e) {
      handleError(e, override, { kind: 'mode', mode });
    } finally {
      setBusy(null);
    }
  };

  const actPower = async (action: PowerAction, override: Override, reason?: string) => {
    if (!client || busy) return;
    setBusy(`power:${action}:${override}`);
    setActionError(null);
    try {
      await client.requestPower(action, override, reason);
      setConflict(null);
    } catch (e) {
      handleError(e, override, { kind: 'power', action });
    } finally {
      setBusy(null);
    }
  };

  const cancelGrace = async () => {
    if (!client || busy) return;
    setBusy('cancel');
    setActionError(null);
    try {
      await client.cancelOverride();
    } catch (e) {
      handleError(e, 'none');
    } finally {
      setBusy(null);
    }
  };

  const confirmGrace = () => {
    if (!conflict) return;
    if (conflict.kind === 'mode' && conflict.mode) void actMode(conflict.mode, 'grace', 'switch with warning');
    else if (conflict.kind === 'power' && conflict.action) void actPower(conflict.action, 'grace', 'switch with warning');
  };

  const copy = async (text: string, label: string) => {
    try {
      await adapter.copyText(text);
      showNotice(`${label} copied`);
    } catch {
      setActionError('Clipboard is unavailable');
    }
  };

  const launch = async () => {
    try {
      await adapter.launchMoonlight(status?.route_hint);
    } catch {
      setActionError('Could not launch Moonlight');
    }
  };

  const saveConfig = (next: ClientConfig) => {
    const saved = sameOrigin ? { ...next, baseUrl: window.location.origin } : next;
    storeConfig(saved);
    setCfg(saved);
    setEditing(false);
    setConnection('connecting');
  };

  if (!cfg || editing || connection === 'auth_error') {
    const authFailed = connection === 'auth_error' && !editing;
    return (
      <Setup
        initial={cfg}
        title={editing ? 'Connection' : authFailed ? 'Token rejected' : 'Connect to master'}
        message={authFailed ? 'The master rejected the token (401). Check the token and the master URL.' : undefined}
        fixedUrl={fixedUrl}
        onSave={saveConfig}
        onCancel={cfg && editing ? () => setEditing(false) : undefined}
      />
    );
  }

  const isBusy = busy !== null;
  const presence = status?.presence;
  const wakingTo = status?.presence === 'WAKING' ? status.desired_mode : null;
  const streamDisabled = isBusy || presence === 'STREAM' || wakingTo === 'STREAM';
  const llmDisabled = isBusy || presence === 'LLM' || wakingTo === 'LLM';
  const sleepDisabled = isBusy || presence === 'SLEEP' || presence === 'OFFLINE' || wakingTo === 'SLEEP';
  const restartDisabled = isBusy || presence === 'SLEEP' || presence === 'OFFLINE';
  const canReturnToDesktop =
    presence === 'STREAM' ||
    presence === 'LLM' ||
    (presence === 'WAKING' && (status?.desired_mode === 'STREAM' || status?.desired_mode === 'LLM'));
  const canWake = presence === 'SLEEP' || presence === 'OFFLINE';

  let resultPanel: React.ReactNode = null;
  if (status) {
    if (status.presence === 'STREAM') {
      resultPanel = (
        <StreamPanel status={status} busy={isBusy} onCopy={(hint) => void copy(hint, 'Address')} onLaunch={() => void launch()} />
      );
    } else if (status.presence === 'LLM') {
      resultPanel = <LLMPanel baseUrl={client?.base ?? cfg.baseUrl} inFlight={status.in_flight_llm} onCopy={(url) => void copy(url, 'Endpoint')} />;
    } else if (status.presence === 'OFFLINE') {
      resultPanel = (
        <section className="kt-panel" aria-label="Gaming machine offline">
          <h2 className="kt-h2">Gaming machine offline</h2>
          <p className="kt-copy">
            No check-in from the agent{status.last_seen ? ` since ${formatTime(status.last_seen)}` : ''}.
          </p>
          {status.last_error && <p className="kt-copy kt-error-text">{status.last_error}</p>}
        </section>
      );
    } else if (status.presence === 'ERROR') {
      resultPanel = (
        <section className="kt-panel kt-error-panel" role="alert" aria-label="Transition error">
          <h2 className="kt-h2">Transition failed</h2>
          <p className="kt-copy">{status.last_error || 'The agent did not reach the target state.'}</p>
          <p className="kt-copy kt-muted">Check the agent on the gaming machine, then request the target again.</p>
        </section>
      );
    } else if (status.presence === 'SLEEP') {
      resultPanel = (
        <section className="kt-panel" aria-label="Machine sleeping">
          <h2 className="kt-h2">Gaming machine sleeping</h2>
          <p className="kt-copy">Use Wake machine to send Wake-on-LAN, or Start stream / Start LLM to wake and switch directly.</p>
        </section>
      );
    } else if (status.presence === 'DESKTOP_ACTIVE' || status.presence === 'DESKTOP_IDLE') {
      resultPanel = (
        <section className="kt-panel" aria-label="Desktop state">
          <h2 className="kt-h2">{status.presence === 'DESKTOP_ACTIVE' ? 'Desktop in use' : 'Desktop idle'}</h2>
          <p className="kt-copy">
            {status.presence === 'DESKTOP_ACTIVE'
              ? 'A primary switch is blocked while the desktop is active. You can switch with a short cancel countdown.'
              : 'The desktop is idle and can be released for a stream or LLM session.'}
          </p>
          {status.inhibitors.length > 0 && (
            <ul className="kt-chips" aria-label="Inhibitors">
              {status.inhibitors.map((inh, i) => (
                <li key={`${inh.kind}-${i}`} className="kt-chip">
                  {inh.detail || inh.kind}
                </li>
              ))}
            </ul>
          )}
        </section>
      );
    }
  }

  return (
    <div className={`kt-app ${embedded ? 'kt-app--compact' : ''}`}>
      <header className="kt-header">
        <div className="kt-brand">Kytkin</div>
        <div className="kt-header__right">
          <span className={`kt-conn kt-conn--${connection}`} title={`Master: ${cfg.baseUrl}`}>
            <span className="kt-conn__dot" aria-hidden="true" />
            {CONN_LABEL[connection]}
          </span>
          <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={() => setEditing(true)}>
            Connection
          </button>
        </div>
      </header>

      {connection === 'offline' && (
        <div className="kt-banner kt-banner--offline" role="status">
          Master unreachable — retrying. Showing the last known state.
        </div>
      )}

      {!status ? (
        <main className="kt-grid">
          <section className="kt-panel kt-placeholder" aria-live="polite">
            <h2 className="kt-h2">{connection === 'offline' ? 'Master unreachable' : 'Connecting to master'}</h2>
            <p className="kt-copy kt-muted">
              {connection === 'offline' ? 'Retrying with backoff. Check the master URL and that the service is running.' : 'Waiting for the first state snapshot.'}
            </p>
          </section>
        </main>
      ) : (
        <main className="kt-grid">
          <section className="kt-col kt-col--main">
            <Instrument status={status} now={now} />

            <section className="kt-panel kt-controls" aria-label="Primary actions">
              {canWake && (
                <button
                  type="button"
                  className="kt-btn kt-btn--primary kt-btn--lg kt-btn--full"
                  onClick={() => void actMode('DESKTOP', 'none', 'wake machine')}
                  disabled={isBusy}
                >
                  Wake machine
                </button>
              )}
              {canReturnToDesktop && (
                <button
                  type="button"
                  className="kt-btn kt-btn--primary kt-btn--lg kt-btn--full"
                  onClick={() => void actMode('DESKTOP', 'none', 'return to desktop')}
                  disabled={isBusy}
                >
                  Return to desktop
                </button>
              )}
              <div className="kt-primary-row">
                <button
                  type="button"
                  className="kt-btn kt-btn--primary kt-btn--lg"
                  onClick={() => void actMode('STREAM', 'none', 'start stream')}
                  disabled={streamDisabled}
                >
                  Start stream
                </button>
                <button
                  type="button"
                  className="kt-btn kt-btn--accent kt-btn--lg"
                  onClick={() => void actMode('LLM', 'none', 'start llm')}
                  disabled={llmDisabled}
                >
                  Start LLM
                </button>
              </div>
              <div className="kt-secondary-row">
                <button
                  type="button"
                  className="kt-btn kt-btn--ghost"
                  onClick={() => void actPower('suspend', 'none', 'sleep')}
                  disabled={sleepDisabled}
                >
                  Sleep
                </button>
                <button
                  type="button"
                  className="kt-btn kt-btn--ghost"
                  onClick={() => void actPower('reboot', 'none', 'restart')}
                  disabled={restartDisabled}
                >
                  Restart
                </button>
                <span className="kt-small kt-muted">Primary actions never force a switch.</span>
              </div>
            </section>

            {resultPanel}
          </section>

          <section className="kt-col kt-col--side">
            {status.last_error && status.presence !== 'OFFLINE' && status.presence !== 'ERROR' && (
              <div className="kt-alert" role="alert">
                <span>Last transition error: {status.last_error}</span>
              </div>
            )}
            {status.presence === 'GRACE_COUNTDOWN' && (
              <GraceCard status={status} now={now} busy={isBusy} onCancel={() => void cancelGrace()} />
            )}
            {status.presence === 'MANUAL_HOLD' && <HoldPanel status={status} now={now} />}
            {actionError && (
              <div className="kt-alert" role="alert">
                <span>{actionError}</span>
                <button type="button" className="kt-btn kt-btn--ghost kt-btn--sm" onClick={() => setActionError(null)}>
                  Dismiss
                </button>
              </div>
            )}
            {conflict && (
              <ConflictPanel
                conflict={conflict}
                busy={isBusy}
                onDismiss={() => setConflict(null)}
                onConfirmGrace={confirmGrace}
              />
            )}
            <RecoveryPanel
              busy={isBusy}
              onForceMode={(mode) => void actMode(mode, 'hard', 'force override')}
              onForcePower={(action) => void actPower(action, 'hard', 'force override')}
            />
            <Timeline entries={timeline} />
          </section>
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
