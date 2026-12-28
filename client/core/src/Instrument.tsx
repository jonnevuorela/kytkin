import type { Status } from './types';
import {
  PRESENCE_LABEL,
  formatRemaining,
  formatTime,
  phaseLabel,
  phaseStep,
  targetLabel,
  toneFor,
} from './util';

const SEGMENTS = 48;
const R_INNER = 92;
const R_OUTER = 107;

interface Props {
  status: Status;
  now: number;
}

function steadyCount(status: Status): number {
  switch (status.presence) {
    case 'DESKTOP_ACTIVE':
      return 31;
    case 'DESKTOP_IDLE':
      return 19;
    case 'STREAM':
      return 40;
    case 'LLM':
      return 34;
    case 'MANUAL_HOLD':
      return 9;
    case 'SLEEP':
      return 6;
    case 'ERROR':
      return SEGMENTS;
    default:
      return 0;
  }
}

function graceFraction(status: Status, now: number): number {
  if (status.grace_deadline) {
    const deadline = new Date(status.grace_deadline).getTime();
    const total = (status.grace_total_s ?? 25) * 1000;
    if (Number.isFinite(deadline) && total > 0) {
      return Math.min(1, Math.max(0, (deadline - now) / total));
    }
  }
  if (status.grace_remaining_s !== undefined && status.grace_total_s) {
    return Math.min(1, Math.max(0, status.grace_remaining_s / status.grace_total_s));
  }
  return 0;
}

export function Instrument({ status, now }: Props) {
  const tone = toneFor(status.presence);
  const waking = status.presence === 'WAKING';
  const grace = status.presence === 'GRACE_COUNTDOWN';

  let lit: number;
  if (grace) {
    lit = Math.round(graceFraction(status, now) * SEGMENTS);
  } else if (waking) {
    lit = 0;
  } else {
    lit = steadyCount(status);
  }

  const lines = [];
  for (let i = 0; i < SEGMENTS; i++) {
    const angle = (i / SEGMENTS) * Math.PI * 2 - Math.PI / 2;
    const cos = Math.cos(angle);
    const sin = Math.sin(angle);
    lines.push(
      <line
        key={i}
        x1={120 + cos * R_INNER}
        y1={120 + sin * R_INNER}
        x2={120 + cos * R_OUTER}
        y2={120 + sin * R_OUTER}
        className={`wc-seg ${i < lit ? 'wc-seg--lit' : 'wc-seg--dim'}`}
      />,
    );
  }

  let center;
  if (grace) {
    const deadline = status.grace_deadline ? new Date(status.grace_deadline).getTime() : 0;
    const remainingMs = deadline ? Math.max(0, deadline - now) : (status.grace_remaining_s ?? 0) * 1000;
    center = (
      <>
        <span className="wc-instrument__value">
          {(remainingMs / 1000).toFixed(1)}
          <small>s</small>
        </span>
        <span className="wc-instrument__caption">{targetLabel(status)}</span>
      </>
    );
  } else if (waking) {
    center = (
      <>
        <span className="wc-instrument__value wc-instrument__value--step">{phaseStep(status.phase) + 1}/4</span>
        <span className="wc-instrument__caption">{phaseLabel(status.phase, status)}</span>
      </>
    );
  } else if (status.presence === 'MANUAL_HOLD' && status.manual_hold_until) {
    const remain = new Date(status.manual_hold_until).getTime() - now;
    center = (
      <>
        <span className="wc-instrument__value wc-instrument__value--step">{formatRemaining(remain)}</span>
        <span className="wc-instrument__caption">hold remaining</span>
      </>
    );
  } else {
    const target =
      status.presence === 'SLEEP' && status.desired_mode !== 'SLEEP'
        ? `→ ${status.desired_mode.toLowerCase()}`
        : status.presence === 'OFFLINE'
          ? 'no check-in'
          : status.presence === 'ERROR'
            ? 'transition failed'
            : 'stable';
    center = (
      <>
        <span className="wc-instrument__presence">{PRESENCE_LABEL[status.presence]}</span>
        <span className="wc-instrument__caption">{target}</span>
      </>
    );
  }

  const step = phaseStep(status.phase);
  const steps = ['Wake', 'Release', 'Start', 'Ready'];

  return (
    <section className="wc-instrument wc-panel" aria-label={`Machine state: ${PRESENCE_LABEL[status.presence]}`}>
      <div className={`wc-instrument__dial wc-tone--${tone}`}>
        <svg viewBox="0 0 240 240" className="wc-instrument__svg" aria-hidden="true">
          <g>{lines}</g>
          {waking && (
            <circle
              cx="120"
              cy="120"
              r="99.5"
              className="wc-instrument__sweep"
              fill="none"
              strokeWidth="3"
              strokeDasharray="46 580"
              strokeLinecap="butt"
            />
          )}
        </svg>
        <div className="wc-instrument__center" aria-live="polite">
          {center}
        </div>
      </div>

      {waking && (
        <ol className="wc-steps" aria-label="Transition progress">
          {steps.map((label, i) => (
            <li
              key={label}
              className={`wc-steps__item ${i < step ? 'is-done' : ''} ${i === step ? 'is-active' : ''}`}
            >
              <span className="wc-steps__bar" />
              <span className="wc-steps__label">{label}</span>
            </li>
          ))}
        </ol>
      )}

      <dl className="wc-meta">
        <div>
          <dt>Version</dt>
          <dd className="wc-num">{status.state_version}</dd>
        </div>
        <div>
          <dt>Last seen</dt>
          <dd className="wc-num">{formatTime(status.last_seen)}</dd>
        </div>
        <div>
          <dt>Input</dt>
          <dd className="wc-num">
            {status.last_input_age_s !== undefined ? `${Math.round(status.last_input_age_s)} s` : '—'}
          </dd>
        </div>
      </dl>
    </section>
  );
}
