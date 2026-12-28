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
import type { ClientConfig, ConnectionState, Mode, Override, PowerAction, Status, TimelineEntry } from './types';
import { formatTime } from './util';
import type { PlatformAdapter } from './platform';

const STORAGE_KEY = 'wolf-control.config.v1';

function loadConfig(): ClientConfig | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const data = JSON.parse(raw) as Partial<ClientConfig>;
    if (typeof data.baseUrl === 'string' && typeof data.token === 'string' && data.baseUrl && data.token) {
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
    // storage can be unavailable in private windows
  }
}

const CONN_LABEL: Record<ConnectionState, string> = {
  connecting: 'Connecting',
  online: 'Online',
  offline: 'Offline',
  auth_error: 'Auth error',
};

export interface WolfControlAppProps {
  adapter: PlatformAdapter;
  embedded?: boolean;
  initialConfig?: ClientConfig | null;
}

export function WolfControlApp({ adapter, embedded = false, initialConfig = null }: WolfControlAppProps) {
  const [cfg, setCfg] = useState<ClientConfig | null>(() => initialConfig ?? loadConfig());
  const [editing, setEditing] = useState(false);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [status, setStatus] = useState<Status | null>(null);
  const [timeline, setTimeline] = useState<TimelineEntry[]>([]);
  const [conflict, setConflict] = useState<Conflict | null>(null);
  const [confirming, setConfirming] = useState(false);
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
    setConfirming(false);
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
      setConfirming(false);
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
          setConfirming(false);
          setConflict({ ...action, code: e.code, message: e.message, presence: status?.presence ?? '' });
        } else {
          setConfirming(false);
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

  const actMode = async (mode: Mode, override: Override, reason?: string) => {
    if (!client || busy) return;
    if (mode !== 'STREAM' && mode !== 'LLM') return;
    setBusy(`mode:${mode}:${override}`);
    setActionError(null);
    try {
      await client.requestMode(mode, override, reason);
      setConflict(null);
      setConfirming(false);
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
      setConfirming(false);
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
    if (conflict.kind === 'mode' && conflict.mode) void actMode(conflict.mode, 'grace', 'grace period requested');
    else if (conflict.kind === 'power' && conflict.action) void actPower(conflict.action, 'grace', 'grace period requested');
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
    storeConfig(next);
    setCfg(next);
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
  const sleepDisabled = isBusy || presence === 'SLEEP' || wakingTo === 'SLEEP';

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
        <section className="wc-panel" aria-label="Gaming machine offline">
          <h2 className="wc-h2">Gaming machine offline</h2>
          <p className="wc-copy">
            No check-in from the agent{status.last_seen ? ` since ${formatTime(status.last_seen)}` : ''}.
          </p>
          {status.last_error && <p className="wc-copy wc-error-text">{status.last_error}</p>}
        </section>
      );
    } else if (status.presence === 'ERROR') {
      resultPanel = (
        <section className="wc-panel wc-error-panel" role="alert" aria-label="Transition error">
          <h2 className="wc-h2">Transition failed</h2>
          <p className="wc-copy">{status.last_error || 'The agent did not reach the target state.'}</p>
          <p className="wc-copy wc-muted">Check the agent on the gaming machine, then request the target again.</p>
        </section>
      );
    } else if (status.presence === 'DESKTOP_ACTIVE' || status.presence === 'DESKTOP_IDLE') {
      resultPanel = (
        <section className="wc-panel" aria-label="Desktop state">
          <h2 className="wc-h2">{status.presence === 'DESKTOP_ACTIVE' ? 'Desktop in use' : 'Desktop idle'}</h2>
          <p className="wc-copy">
            {status.presence === 'DESKTOP_ACTIVE'
              ? 'A primary switch is blocked while the desktop is active. You can request a 25 second warning.'
              : 'The desktop is idle and can be released for a stream or LLM session.'}
          </p>
          {status.inhibitors.length > 0 && (
            <ul className="wc-chips" aria-label="Inhibitors">
              {status.inhibitors.map((inh, i) => (
                <li key={`${inh.kind}-${i}`} className="wc-chip">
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
    <div className={`wc-app ${embedded ? 'wc-app--compact' : ''}`}>
      <header className="wc-header">
        <div className="wc-brand">Wolf Control</div>
        <div className="wc-header__right">
          <span className={`wc-conn wc-conn--${connection}`} title={`Master: ${cfg.baseUrl}`}>
            <span className="wc-conn__dot" aria-hidden="true" />
            {CONN_LABEL[connection]}
          </span>
          <button type="button" className="wc-btn wc-btn--ghost wc-btn--sm" onClick={() => setEditing(true)}>
            Connection
          </button>
        </div>
      </header>

      {connection === 'offline' && (
        <div className="wc-banner wc-banner--offline" role="status">
          Master unreachable — retrying. Showing the last known state.
        </div>
      )}

      {!status ? (
        <main className="wc-grid">
          <section className="wc-panel wc-placeholder" aria-live="polite">
            <h2 className="wc-h2">{connection === 'offline' ? 'Master unreachable' : 'Connecting to master'}</h2>
            <p className="wc-copy wc-muted">
              {connection === 'offline' ? 'Retrying with backoff. Check the master URL and that the service is running.' : 'Waiting for the first state snapshot.'}
            </p>
          </section>
        </main>
      ) : (
        <main className="wc-grid">
          <section className="wc-col wc-col--main">
            <Instrument status={status} now={now} />

            <section className="wc-panel wc-controls" aria-label="Primary actions">
              <div className="wc-primary-row">
                <button
                  type="button"
                  className="wc-btn wc-btn--primary wc-btn--lg"
                  onClick={() => void actMode('STREAM', 'none', 'start stream')}
                  disabled={streamDisabled}
                >
                  Start stream
                </button>
                <button
                  type="button"
                  className="wc-btn wc-btn--accent wc-btn--lg"
                  onClick={() => void actMode('LLM', 'none', 'start llm')}
                  disabled={llmDisabled}
                >
                  Start LLM
                </button>
              </div>
              <div className="wc-secondary-row">
                <button
                  type="button"
                  className="wc-btn wc-btn--ghost"
                  onClick={() => void actPower('suspend', 'none', 'sleep')}
                  disabled={sleepDisabled}
                >
                  Sleep
                </button>
                <span className="wc-small wc-muted">Primary actions never force a switch.</span>
              </div>
            </section>

            {resultPanel}
          </section>

          <section className="wc-col wc-col--side">
            {status.presence === 'GRACE_COUNTDOWN' && (
              <GraceCard status={status} now={now} busy={isBusy} onCancel={() => void cancelGrace()} />
            )}
            {status.presence === 'MANUAL_HOLD' && <HoldPanel status={status} now={now} />}
            {actionError && (
              <div className="wc-alert" role="alert">
                <span>{actionError}</span>
                <button type="button" className="wc-btn wc-btn--ghost wc-btn--sm" onClick={() => setActionError(null)}>
                  Dismiss
                </button>
              </div>
            )}
            {conflict && (
              <ConflictPanel
                conflict={conflict}
                confirming={confirming}
                busy={isBusy}
                onAskConfirm={() => setConfirming(true)}
                onDismiss={() => {
                  setConfirming(false);
                  setConflict(null);
                }}
                onConfirmGrace={confirmGrace}
                onCancelConfirm={() => setConfirming(false)}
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
        <div className="wc-notice" role="status">
          {notice}
        </div>
      )}
    </div>
  );
}
