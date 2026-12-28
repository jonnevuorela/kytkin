import { useEffect, useRef, useState } from 'react';
import type { PowerAction, Status, TimelineEntry } from './types';
import { formatRemaining, formatTime, targetLabel } from './util';

interface HoldButtonProps {
  label: string;
  onConfirm: () => void;
  disabled?: boolean;
  durationMs?: number;
}

export function HoldButton({ label, onConfirm, disabled = false, durationMs = 2000 }: HoldButtonProps) {
  const [progress, setProgress] = useState(0);
  const [holding, setHolding] = useState(false);
  const raf = useRef<number | null>(null);
  const startedAt = useRef(0);
  const holdingRef = useRef(false);

  const stop = () => {
    holdingRef.current = false;
    if (raf.current !== null) cancelAnimationFrame(raf.current);
    raf.current = null;
    setHolding(false);
    setProgress(0);
  };

  useEffect(
    () => () => {
      holdingRef.current = false;
      if (raf.current !== null) cancelAnimationFrame(raf.current);
    },
    [],
  );

  const begin = () => {
    if (disabled || holdingRef.current) return;
    holdingRef.current = true;
    setHolding(true);
    startedAt.current = performance.now();
    const tick = (t: number) => {
      if (!holdingRef.current) return;
      const p = Math.min(1, (t - startedAt.current) / durationMs);
      setProgress(p);
      if (p >= 1) {
        holdingRef.current = false;
        raf.current = null;
        setHolding(false);
        setProgress(0);
        onConfirm();
        return;
      }
      raf.current = requestAnimationFrame(tick);
    };
    raf.current = requestAnimationFrame(tick);
  };

  return (
    <button
      type="button"
      className={`kt-btn kt-btn--danger kt-hold ${holding ? 'is-holding' : ''}`}
      disabled={disabled}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        begin();
      }}
      onPointerUp={stop}
      onPointerCancel={stop}
      onPointerLeave={() => {
        if (holdingRef.current) stop();
      }}
      onKeyDown={(e) => {
        if ((e.key === ' ' || e.key === 'Enter') && !e.repeat) {
          e.preventDefault();
          begin();
        }
      }}
      onKeyUp={(e) => {
        if (e.key === ' ' || e.key === 'Enter') stop();
      }}
      onBlur={stop}
      aria-label={`${label}. Hold for ${Math.round(durationMs / 1000)} seconds.`}
    >
      <span className="kt-hold__fill" style={{ transform: `scaleX(${progress})` }} aria-hidden="true" />
      <span className="kt-hold__label">{label}</span>
    </button>
  );
}

type RecoveryMode = 'DESKTOP' | 'STREAM' | 'LLM';
type ForceTarget = RecoveryMode | 'suspend' | 'poweroff' | 'reboot';

const FORCE_TARGETS: { value: ForceTarget; label: string }[] = [
  { value: 'DESKTOP', label: 'Desktop' },
  { value: 'STREAM', label: 'Stream' },
  { value: 'LLM', label: 'LLM' },
  { value: 'suspend', label: 'Sleep' },
  { value: 'reboot', label: 'Restart' },
  { value: 'poweroff', label: 'Power off' },
];

interface RecoveryPanelProps {
  busy: boolean;
  onForceMode: (mode: RecoveryMode) => void;
  onForcePower: (action: PowerAction) => void;
}

export function RecoveryPanel({ busy, onForceMode, onForcePower }: RecoveryPanelProps) {
  const [target, setTarget] = useState<ForceTarget>('STREAM');
  const [ack, setAck] = useState(false);

  const confirm = () => {
    setAck(false);
    if (target === 'DESKTOP' || target === 'STREAM' || target === 'LLM') onForceMode(target);
    else onForcePower(target);
  };

  const label = FORCE_TARGETS.find((t) => t.value === target)?.label ?? target;

  return (
    <details className="kt-panel kt-recovery">
      <summary className="kt-recovery__summary">Override and recovery</summary>
      <div className="kt-recovery__body">
        <p className="kt-copy">
          A force switch skips the 25 second warning and can interrupt an active desktop session. Unsaved work can be
          lost.
        </p>
        <div className="kt-segmented" role="group" aria-label="Force target">
          {FORCE_TARGETS.map((t) => (
            <button
              key={t.value}
              type="button"
              className={`kt-segmented__btn ${target === t.value ? 'is-selected' : ''}`}
              aria-pressed={target === t.value}
              onClick={() => setTarget(t.value)}
              disabled={busy}
            >
              {t.label}
            </button>
          ))}
        </div>
        <label className="kt-check">
          <input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} disabled={busy} />
          <span>I understand unsaved work may be lost.</span>
        </label>
        <HoldButton label={`Hold 2 s to force ${label}`} onConfirm={confirm} disabled={!ack || busy} />
      </div>
    </details>
  );
}

export interface Conflict {
  kind: 'mode' | 'power';
  mode?: 'DESKTOP' | 'STREAM' | 'LLM';
  action?: PowerAction;
  code: string;
  message: string;
  presence: string;
}

interface ConflictPanelProps {
  conflict: Conflict;
  confirming: boolean;
  busy: boolean;
  onAskConfirm: () => void;
  onDismiss: () => void;
  onConfirmGrace: () => void;
  onCancelConfirm: () => void;
}

export function ConflictPanel({
  conflict,
  confirming,
  busy,
  onAskConfirm,
  onDismiss,
  onConfirmGrace,
  onCancelConfirm,
}: ConflictPanelProps) {
  const target =
    conflict.kind === 'mode'
      ? conflict.mode === 'STREAM'
        ? 'Stream'
        : conflict.mode === 'LLM'
          ? 'LLM'
          : 'Desktop'
      : conflict.action === 'suspend'
        ? 'Sleep'
        : conflict.action === 'reboot'
          ? 'Restart'
          : 'Power off';
  const canGrace = conflict.code === 'desktop_active' || conflict.code === 'session_active';

  if (confirming) {
    return (
      <section className="kt-panel kt-conflict" role="alert" aria-label="Confirm grace period">
        <h2 className="kt-h2">Switch to {target} with a 25 s warning</h2>
        <p className="kt-copy">
          The machine stays usable for 25 seconds, then the desktop session is closed and {target} starts. Save your
          work now.
        </p>
        <p className="kt-copy kt-muted">
          The switch can be cancelled from the machine by moving the mouse or pressing a key, or from this panel.
        </p>
        <div className="kt-actions">
          <button type="button" className="kt-btn kt-btn--primary" onClick={onConfirmGrace} disabled={busy}>
            Start 25 s warning
          </button>
          <button type="button" className="kt-btn" onClick={onCancelConfirm} disabled={busy}>
            Keep desktop
          </button>
        </div>
      </section>
    );
  }

  return (
    <section className="kt-panel kt-conflict" role="alert" aria-label="Switch blocked">
      <h2 className="kt-h2">{conflict.kind === 'mode' ? 'Switch blocked' : 'Power action blocked'}</h2>
      <p className="kt-conflict__reason">{conflict.message}</p>
      <div className="kt-actions">
        {canGrace && (
          <button type="button" className="kt-btn kt-btn--primary" onClick={onAskConfirm} disabled={busy}>
            Request switch (25 s warning)
          </button>
        )}
        <button type="button" className="kt-btn" onClick={onDismiss} disabled={busy}>
          Dismiss
        </button>
      </div>
      {!canGrace && (
        <p className="kt-copy kt-muted">Forcing a switch is available under Override and recovery.</p>
      )}
    </section>
  );
}

interface GraceCardProps {
  status: Status;
  now: number;
  busy: boolean;
  onCancel: () => void;
}

export function GraceCard({ status, now, busy, onCancel }: GraceCardProps) {
  const deadline = status.grace_deadline ? new Date(status.grace_deadline).getTime() : 0;
  const remainingMs = deadline ? Math.max(0, deadline - now) : (status.grace_remaining_s ?? 0) * 1000;
  const totalMs = (status.grace_total_s ?? 25) * 1000;
  const fraction = totalMs > 0 ? Math.min(1, Math.max(0, remainingMs / totalMs)) : 0;
  const sec = (remainingMs / 1000).toFixed(1);
  const target = targetLabel(status);
  const isPower = status.pending_power === 'suspend' || status.pending_power === 'poweroff';

  return (
    <section className="kt-panel kt-grace" role="alert" aria-label="Grace countdown">
      <div className="kt-grace__head">
        <h2 className="kt-h2">{isPower ? `${target} in` : `Switching to ${target} in`}</h2>
        <span className="kt-grace__time kt-num">{sec} s</span>
      </div>
      <div className="kt-progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(fraction * 100)}>
        <span className="kt-progress__fill" style={{ transform: `scaleX(${fraction})` }} />
      </div>
      <p className="kt-copy kt-muted">
        Cancel here, or move the mouse or press a key on the machine. A local cancel activates manual hold for 30
        minutes.
      </p>
      <div className="kt-actions">
        <button type="button" className="kt-btn kt-btn--danger" onClick={onCancel} disabled={busy}>
          Cancel switch
        </button>
      </div>
    </section>
  );
}

interface HoldPanelProps {
  status: Status;
  now: number;
}

export function HoldPanel({ status, now }: HoldPanelProps) {
  if (status.presence !== 'MANUAL_HOLD') return null;
  let remaining = '';
  let until = '';
  if (status.manual_hold_until) {
    const t = new Date(status.manual_hold_until).getTime();
    remaining = formatRemaining(t - now);
    until = formatTime(status.manual_hold_until);
  }
  return (
    <section className="kt-panel kt-hold-panel" aria-label="Manual hold">
      <h2 className="kt-h2">Manual hold</h2>
      <p className="kt-copy">
        Automatic and grace switches are paused{remaining ? ` for ${remaining}` : ''}
        {until ? ` (until ${until})` : ''}.
      </p>
      <p className="kt-copy kt-muted">A force switch is available under Override and recovery.</p>
    </section>
  );
}

interface StreamPanelProps {
  status: Status;
  busy: boolean;
  onCopy: (text: string) => void;
  onLaunch: () => void;
}

export function StreamPanel({ status, busy, onCopy, onLaunch }: StreamPanelProps) {
  const hint = status.route_hint;
  return (
    <section className="kt-panel kt-ready" aria-label="Stream ready">
      <h2 className="kt-h2">Stream is running</h2>
      {hint ? (
        <>
          <p className="kt-copy">Connect with Moonlight using this address:</p>
          <code className="kt-code">{hint}</code>
        </>
      ) : (
        <p className="kt-copy">Connect with Moonlight to the gaming machine. Wolf is ready.</p>
      )}
      <div className="kt-actions">
        {hint && (
          <button type="button" className="kt-btn" onClick={() => onCopy(hint)}>
            Copy address
          </button>
        )}
        <button type="button" className="kt-btn kt-btn--primary" onClick={onLaunch} disabled={busy}>
          Launch Moonlight
        </button>
      </div>
    </section>
  );
}

interface LLMPanelProps {
  baseUrl: string;
  inFlight: number;
  onCopy: (text: string) => void;
}

export function LLMPanel({ baseUrl, inFlight, onCopy }: LLMPanelProps) {
  const endpoint = `${baseUrl.replace(/\/+$/, '')}/v1`;
  return (
    <section className="kt-panel kt-ready" aria-label="LLM ready">
      <h2 className="kt-h2">LLM is ready</h2>
      <p className="kt-copy">OpenAI-compatible endpoint:</p>
      <code className="kt-code">{endpoint}</code>
      <div className="kt-actions">
        <button type="button" className="kt-btn" onClick={() => onCopy(endpoint)}>
          Copy endpoint
        </button>
      </div>
      {inFlight > 0 && <p className="kt-copy kt-muted kt-num">{inFlight} request{inFlight === 1 ? '' : 's'} in flight</p>}
    </section>
  );
}

interface TimelineProps {
  entries: TimelineEntry[];
}

export function Timeline({ entries }: TimelineProps) {
  const rows = [...entries].reverse().slice(0, 14);
  return (
    <section className="kt-panel kt-timeline" aria-label="Events">
      <h2 className="kt-h2">Events</h2>
      {rows.length === 0 ? (
        <p className="kt-copy kt-muted">No events yet. State changes and commands appear here.</p>
      ) : (
        <ol className="kt-log">
          {rows.map((e) => (
            <li key={e.id} className={`kt-log__item kt-log__item--${e.kind}`}>
              <time className="kt-log__time kt-num" dateTime={e.time}>
                {formatTime(e.time)}
              </time>
              <span className="kt-log__msg">{e.message}</span>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
