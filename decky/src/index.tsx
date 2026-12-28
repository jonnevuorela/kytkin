import { useEffect, useState, type CSSProperties } from 'react';
import { callable, definePlugin } from '@decky/api';
import { ConfirmModal, Focusable, TextField, showModal } from '@decky/ui';
import {
  PRESENCE_LABEL,
  formatRemaining,
  formatTime,
  phaseLabel,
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
  offline: 'Host unreachable',
  auth_error: 'Token rejected',
};

type IconName =
  | 'clutch'
  | 'stream'
  | 'chip'
  | 'monitor'
  | 'moon'
  | 'restart'
  | 'power'
  | 'settings'
  | 'warn'
  | 'close'
  | 'shield'
  | 'check'
  | 'chevron'
  | 'launch';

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
    case 'chip':
      return (
        <svg {...common}>
          <rect x="7" y="7" width="10" height="10" rx="2" />
          <path d="M9 3v4M15 3v4M9 17v4M15 17v4M3 9h4M3 15h4M17 9h4M17 15h4" />
          <circle cx="12" cy="12" r="2" />
        </svg>
      );
    case 'monitor':
      return (
        <svg {...common}>
          <rect x="3" y="4" width="18" height="12" rx="2.2" />
          <path d="M8 20h8M12 16v4" />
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
    case 'settings':
      return (
        <svg {...common}>
          <path d="M4 7h10M18 7h2M4 17h2M10 17h10M4 12h16" />
          <circle cx="16" cy="7" r="2" />
          <circle cx="8" cy="17" r="2" />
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
    case 'chevron':
      return (
        <svg {...common}>
          <path d="m6 9 6 6 6-6" />
        </svg>
      );
    case 'launch':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="9" />
          <path d="m10 8 6 4-6 4z" fill="currentColor" stroke="none" />
        </svg>
      );
  }
}

interface ActionTileProps {
  icon: IconName;
  label: string;
  hint?: string;
  tone?: Tone;
  disabled?: boolean;
  wide?: boolean;
  onClick: () => void;
}

function ActionTile({ icon, label, hint, tone = 'steel', disabled = false, wide = false, onClick }: ActionTileProps) {
  const press = () => {
    if (!disabled) onClick();
  };
  return (
    <Focusable
      className={`ktd-tile ktd-tone--${tone} ${wide ? 'ktd-tile--wide' : ''} ${disabled ? 'is-disabled' : ''}`}
      focusClassName="ktd-tile--focus"
      onActivate={press}
      onClick={press}
      role="button"
      aria-disabled={disabled}
      aria-label={hint ? `${label}. ${hint}` : label}
    >
      <span className="ktd-tile__icon">
        <Icon name={icon} size={22} />
      </span>
      <span className="ktd-tile__body">
        <span className="ktd-tile__label">{label}</span>
        {hint && <span className="ktd-tile__hint">{hint}</span>}
      </span>
    </Focusable>
  );
}

const DECKY_CSS = `
.ktd {
  --ktd-text: #f2f5f8;
  --ktd-muted: #8f9aa8;
  --ktd-border: rgba(255, 255, 255, 0.08);
  --ktd-card: #14181e;
  --ktd-accent: #f0a24a;
  --ktd-accent-rgb: 240, 162, 74;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 4px 2px 16px;
  color: var(--ktd-text);
  font-family: "Motiva Sans", "IBM Plex Sans", system-ui, sans-serif;
}
.ktd *,
.ktd *::before,
.ktd *::after {
  box-sizing: border-box;
}
.ktd-tone--amber { --ktd-accent: #f0a24a; --ktd-accent-rgb: 240, 162, 74; }
.ktd-tone--sage { --ktd-accent: #63d19a; --ktd-accent-rgb: 99, 209, 154; }
.ktd-tone--teal { --ktd-accent: #55c2d1; --ktd-accent-rgb: 85, 194, 209; }
.ktd-tone--red { --ktd-accent: #ef6b6b; --ktd-accent-rgb: 239, 107, 107; }
.ktd-tone--steel { --ktd-accent: #8b98a8; --ktd-accent-rgb: 139, 152, 168; }

.ktd-hero {
  position: relative;
  overflow: hidden;
  border-radius: 16px;
  padding: 14px 16px 14px;
  background:
    radial-gradient(120% 140% at 100% 0%, rgba(var(--ktd-accent-rgb), 0.24), transparent 56%),
    linear-gradient(148deg, rgba(29, 36, 45, 0.98), rgba(11, 14, 18, 0.99));
  border: 1px solid rgba(var(--ktd-accent-rgb), 0.34);
  box-shadow: 0 16px 38px rgba(0, 0, 0, 0.48), inset 0 1px 0 rgba(255, 255, 255, 0.06);
}
.ktd-hero::after {
  content: "";
  position: absolute;
  inset: 0;
  background: linear-gradient(120deg, transparent 25%, rgba(255, 255, 255, 0.035) 45%, transparent 65%);
  pointer-events: none;
}
.ktd-hero__top {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.ktd-brand {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ktd-brand__mark {
  width: 28px;
  height: 28px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  color: #11151a;
  background: linear-gradient(135deg, #f6c177, #e08a3c);
  box-shadow: 0 4px 14px rgba(240, 162, 74, 0.35);
}
.ktd-brand__name {
  font-size: 11px;
  font-weight: 800;
  letter-spacing: 0.18em;
  color: rgba(255, 255, 255, 0.82);
}
.ktd-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 9px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.32);
  border: 1px solid rgba(255, 255, 255, 0.09);
  color: var(--ktd-muted);
  font-size: 9px;
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  white-space: nowrap;
}
.ktd-pill__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #8b98a8;
}
.ktd-pill--online .ktd-pill__dot {
  background: #63d19a;
  box-shadow: 0 0 10px rgba(99, 209, 154, 0.9);
  animation: ktd-blink 2.2s ease-in-out infinite;
}
.ktd-pill--connecting .ktd-pill__dot {
  background: #f0a24a;
  box-shadow: 0 0 10px rgba(240, 162, 74, 0.8);
  animation: ktd-blink 1.1s ease-in-out infinite;
}
.ktd-pill--offline .ktd-pill__dot,
.ktd-pill--auth_error .ktd-pill__dot {
  background: #ef6b6b;
  box-shadow: 0 0 10px rgba(239, 107, 107, 0.8);
}
.ktd-spinner {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  border: 2px solid rgba(255, 255, 255, 0.2);
  border-top-color: var(--ktd-accent);
  animation: ktd-spin 0.7s linear infinite;
}
.ktd-hero__main {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 12px;
}
.ktd-hero__copy {
  min-width: 0;
  flex: 1;
}
.ktd-hero__eyebrow,
.ktd-section__title {
  font-size: 9px;
  font-weight: 800;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: rgba(255, 255, 255, 0.42);
}
.ktd-hero__title {
  margin-top: 4px;
  font-size: 25px;
  font-weight: 700;
  line-height: 1.08;
  letter-spacing: -0.01em;
  color: var(--ktd-text);
  text-shadow: 0 2px 18px rgba(var(--ktd-accent-rgb), 0.22);
}
.ktd-hero__detail {
  margin-top: 5px;
  font-size: 11px;
  line-height: 1.35;
  color: var(--ktd-muted);
  overflow-wrap: anywhere;
}
.ktd-orb {
  position: relative;
  width: 72px;
  height: 72px;
  flex: none;
  display: grid;
  place-items: center;
}
.ktd-orb__glow {
  position: absolute;
  inset: 8px;
  border-radius: 50%;
  background: rgba(var(--ktd-accent-rgb), 0.32);
  filter: blur(13px);
  animation: ktd-breathe 2.8s ease-in-out infinite;
}
.ktd-orb__ring {
  position: absolute;
  inset: 0;
  border-radius: 50%;
  background: conic-gradient(var(--ktd-accent) 290deg, rgba(255, 255, 255, 0.08) 0deg);
  -webkit-mask: radial-gradient(farthest-side, transparent calc(100% - 4px), #000 calc(100% - 3px));
  mask: radial-gradient(farthest-side, transparent calc(100% - 4px), #000 calc(100% - 3px));
}
.ktd-orb.is-spinning .ktd-orb__ring {
  background: conic-gradient(rgba(255, 255, 255, 0.06), var(--ktd-accent), rgba(255, 255, 255, 0.06), var(--ktd-accent));
  animation: ktd-spin 1.5s linear infinite;
}
.ktd-orb__core {
  position: relative;
  width: 48px;
  height: 48px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  color: var(--ktd-accent);
  background: radial-gradient(circle at 35% 30%, rgba(255, 255, 255, 0.13), rgba(9, 12, 16, 0.97));
  border: 1px solid rgba(var(--ktd-accent-rgb), 0.45);
  box-shadow: inset 0 0 16px rgba(var(--ktd-accent-rgb), 0.18), 0 4px 14px rgba(0, 0, 0, 0.4);
}
.ktd-progress {
  position: relative;
  z-index: 1;
  height: 5px;
  margin-top: 12px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.08);
  overflow: hidden;
}
.ktd-progress__fill {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: linear-gradient(90deg, rgba(var(--ktd-accent-rgb), 0.55), var(--ktd-accent));
  box-shadow: 0 0 12px rgba(var(--ktd-accent-rgb), 0.65);
  transition: width 0.25s linear;
}
.ktd-progress.is-indeterminate .ktd-progress__fill {
  width: 36%;
  animation: ktd-scan 1.2s ease-in-out infinite;
}
.ktd-chips {
  position: relative;
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 11px;
}
.ktd-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 7px;
  border-radius: 6px;
  background: rgba(0, 0, 0, 0.28);
  border: 1px solid rgba(255, 255, 255, 0.07);
  font-family: ui-monospace, "IBM Plex Mono", monospace;
  font-size: 9.5px;
  letter-spacing: 0.03em;
  color: var(--ktd-muted);
  white-space: nowrap;
}
.ktd-chip b {
  font-size: 8px;
  font-weight: 800;
  letter-spacing: 0.1em;
  color: rgba(255, 255, 255, 0.42);
}
.ktd-chip--accent {
  color: var(--ktd-accent);
  border-color: rgba(var(--ktd-accent-rgb), 0.3);
  background: rgba(var(--ktd-accent-rgb), 0.1);
}

.ktd-section {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 4px 0;
}
.ktd-section__meta {
  font-family: ui-monospace, "IBM Plex Mono", monospace;
  font-size: 9px;
  letter-spacing: 0.08em;
  color: rgba(255, 255, 255, 0.34);
}
.ktd-card {
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border-radius: 14px;
  background:
    radial-gradient(120% 130% at 0% 0%, rgba(var(--ktd-accent-rgb), 0.09), transparent 55%),
    linear-gradient(158deg, rgba(25, 31, 39, 0.96), rgba(12, 15, 19, 0.98));
  border: 1px solid var(--ktd-border);
  box-shadow: 0 10px 26px rgba(0, 0, 0, 0.3), inset 0 1px 0 rgba(255, 255, 255, 0.04);
}
.ktd-card--alert {
  border-color: rgba(var(--ktd-accent-rgb), 0.38);
  background:
    radial-gradient(120% 130% at 0% 0%, rgba(var(--ktd-accent-rgb), 0.17), transparent 58%),
    linear-gradient(156deg, rgba(29, 26, 29, 0.97), rgba(13, 15, 19, 0.98));
}
.ktd-card__head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}
.ktd-card__icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  flex: none;
  display: grid;
  place-items: center;
  color: var(--ktd-accent);
  background: rgba(var(--ktd-accent-rgb), 0.13);
  border: 1px solid rgba(var(--ktd-accent-rgb), 0.28);
  box-shadow: inset 0 0 12px rgba(var(--ktd-accent-rgb), 0.12);
}
.ktd-card__title {
  font-size: 13px;
  font-weight: 700;
  line-height: 1.25;
  color: var(--ktd-text);
}
.ktd-card__sub {
  margin-top: 2px;
  font-size: 11px;
  line-height: 1.35;
  color: var(--ktd-muted);
  overflow-wrap: anywhere;
}
.ktd-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}
.ktd-tile {
  position: relative;
  overflow: hidden;
  display: flex;
  align-items: center;
  gap: 9px;
  min-height: 60px;
  padding: 9px 10px;
  border-radius: 12px;
  cursor: pointer;
  background:
    radial-gradient(120% 130% at 0% 0%, rgba(var(--ktd-accent-rgb), 0.15), transparent 58%),
    linear-gradient(150deg, rgba(30, 37, 46, 0.96), rgba(14, 18, 23, 0.97));
  border: 1px solid rgba(255, 255, 255, 0.08);
  box-shadow: 0 5px 16px rgba(0, 0, 0, 0.28), inset 0 1px 0 rgba(255, 255, 255, 0.04);
  transition: transform 0.16s ease, box-shadow 0.16s ease, border-color 0.16s ease, background 0.16s ease, opacity 0.16s ease;
}
.ktd-tile--wide {
  grid-column: 1 / -1;
  min-height: 56px;
}
.ktd-tile--focus,
.ktd-tile:focus,
.ktd-recovery__toggle.ktd-tile--focus,
.ktd-recovery__toggle:focus {
  outline: none;
  transform: translateY(-1px) scale(1.015);
  border-color: rgba(var(--ktd-accent-rgb), 0.7);
  box-shadow: 0 0 0 2px rgba(var(--ktd-accent-rgb), 0.32), 0 12px 26px rgba(0, 0, 0, 0.48);
  background:
    radial-gradient(120% 130% at 0% 0%, rgba(var(--ktd-accent-rgb), 0.24), transparent 60%),
    linear-gradient(150deg, rgba(39, 47, 58, 0.99), rgba(16, 21, 27, 0.99));
}
.ktd-tile:active {
  transform: scale(0.985);
}
.ktd-tile.is-disabled {
  opacity: 0.34;
  filter: saturate(0.45);
  cursor: default;
}
.ktd-tile__icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  flex: none;
  display: grid;
  place-items: center;
  color: var(--ktd-accent);
  background: rgba(var(--ktd-accent-rgb), 0.13);
  border: 1px solid rgba(var(--ktd-accent-rgb), 0.28);
  box-shadow: inset 0 0 12px rgba(var(--ktd-accent-rgb), 0.12);
}
.ktd-tile__body {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.ktd-tile__label {
  font-size: 13px;
  font-weight: 650;
  line-height: 1.15;
  color: var(--ktd-text);
}
.ktd-tile__hint {
  font-size: 10.5px;
  line-height: 1.25;
  color: var(--ktd-muted);
}
.ktd-code {
  display: block;
  padding: 9px 10px;
  border-radius: 9px;
  background: rgba(0, 0, 0, 0.32);
  border: 1px solid rgba(255, 255, 255, 0.08);
  font-family: ui-monospace, "IBM Plex Mono", monospace;
  font-size: 11px;
  line-height: 1.35;
  color: var(--ktd-text);
  overflow-wrap: anywhere;
  user-select: text;
}
.ktd-recovery {
  padding: 0;
  gap: 0;
}
.ktd-recovery__toggle {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 12px;
  border-radius: 14px;
  cursor: pointer;
  transition: background 0.16s ease, box-shadow 0.16s ease;
}
.ktd-recovery__icon {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  flex: none;
  display: grid;
  place-items: center;
  color: var(--ktd-accent);
  background: rgba(var(--ktd-accent-rgb), 0.12);
  border: 1px solid rgba(var(--ktd-accent-rgb), 0.25);
}
.ktd-recovery__text {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.ktd-chevron {
  display: grid;
  place-items: center;
  color: var(--ktd-muted);
  transition: transform 0.2s ease;
}
.ktd-chevron.is-open {
  transform: rotate(180deg);
}
.ktd-recovery__body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 0 10px 10px;
}
.ktd-grid--force {
  gap: 6px;
}
.ktd-grid--force .ktd-tile {
  min-height: 46px;
  padding: 7px 9px;
  gap: 8px;
  border-radius: 10px;
}
.ktd-grid--force .ktd-tile__icon {
  width: 28px;
  height: 28px;
  border-radius: 8px;
}
.ktd-grid--force .ktd-tile__label {
  font-size: 12px;
}
.ktd-field {
  width: 100%;
}
.ktd-field > div {
  width: 100% !important;
}
.ktd-inline-error {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 9px 10px;
  border-radius: 9px;
  background: rgba(239, 107, 107, 0.12);
  border: 1px solid rgba(239, 107, 107, 0.35);
  color: #ffd8d8;
  font-size: 11px;
  line-height: 1.35;
}
@keyframes ktd-spin {
  to { transform: rotate(360deg); }
}
@keyframes ktd-breathe {
  0%, 100% { opacity: 0.45; transform: scale(0.9); }
  50% { opacity: 0.9; transform: scale(1.08); }
}
@keyframes ktd-blink {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.35; }
}
@keyframes ktd-scan {
  0% { transform: translateX(-120%); }
  100% { transform: translateX(320%); }
}
@media (prefers-reduced-motion: reduce) {
  .ktd *,
  .ktd *::before,
  .ktd *::after {
    animation-duration: 0.001ms !important;
    animation-iteration-count: 1 !important;
    transition-duration: 0.001ms !important;
  }
}
`;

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

  const requestGrace = (c: Conflict) => {
    if (c.kind === 'mode' && c.mode) void actMode(c.mode, 'grace');
    else if (c.kind === 'power' && c.action) void actPower(c.action, 'grace');
  };

  const askForce = (label: string, run: () => void) => {
    showModal(
      <ConfirmModal
        strTitle={`Force ${label}`}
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

  if (!cfg || editing || connection === 'auth_error') {
    const authFailed = connection === 'auth_error' && !editing;
    const setupTone: Tone = authFailed ? 'red' : 'amber';
    return (
      <>
        <style>{DECKY_CSS}</style>
        <div className="ktd">
          <div className={`ktd-hero ktd-tone--${setupTone}`}>
            <div className="ktd-hero__top">
              <div className="ktd-brand">
                <span className="ktd-brand__mark">
                  <Icon name="clutch" size={16} />
                </span>
                <span className="ktd-brand__name">KYTKIN</span>
              </div>
              <span className="ktd-pill">
                <span className="ktd-pill__dot" />
                {authFailed ? 'Auth error' : 'Setup'}
              </span>
            </div>
            <div className="ktd-hero__main">
              <div className="ktd-hero__copy">
                <div className="ktd-hero__eyebrow">Control plane link</div>
                <div className="ktd-hero__title">{authFailed ? 'Token rejected' : editing ? 'Connection' : 'Connect to master'}</div>
                <div className="ktd-hero__detail">
                  {authFailed ? 'Check the token and the master URL.' : 'Point this Deck at your Kytkin master.'}
                </div>
              </div>
              <div className="ktd-orb">
                <span className="ktd-orb__glow" aria-hidden="true" />
                <span className="ktd-orb__ring" aria-hidden="true" />
                <span className="ktd-orb__core">
                  <Icon name="settings" size={22} />
                </span>
              </div>
            </div>
          </div>
          <div className="ktd-card ktd-tone--steel">
            <div className="ktd-field">
              <TextField
                label="Master URL"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                mustBeURL
                placeholder="http://100.64.0.10:8787"
              />
            </div>
            <div className="ktd-field">
              <TextField label="Access token" value={token} onChange={(e) => setToken(e.target.value)} bIsPassword />
            </div>
            {error && (
              <div className="ktd-inline-error">
                <Icon name="warn" size={16} />
                <span>{error}</span>
              </div>
            )}
            <div className="ktd-grid">
              <ActionTile
                wide
                tone="sage"
                icon="check"
                label="Save connection"
                disabled={!url.trim() || !token.trim()}
                onClick={saveConnection}
              />
              {cfg && editing && !authFailed && (
                <ActionTile
                  wide
                  tone="steel"
                  icon="close"
                  label="Cancel"
                  onClick={() => {
                    setEditing(false);
                    setUrl(cfg.baseUrl);
                    setToken(cfg.token);
                    setError(null);
                  }}
                />
              )}
            </div>
          </div>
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
  const streamDisabled = isBusy || p === 'STREAM' || wakingTo === 'STREAM';
  const llmDisabled = isBusy || p === 'LLM' || wakingTo === 'LLM';
  const sleepDisabled = isBusy || p === 'SLEEP' || p === 'OFFLINE' || wakingTo === 'SLEEP';

  const tone: Tone = status
    ? toneFor(status.presence)
    : connection === 'online'
      ? 'sage'
      : connection === 'offline'
        ? 'red'
        : 'amber';
  const isGrace = p === 'GRACE_COUNTDOWN';
  const isWaking = p === 'WAKING';
  const isManualHold = p === 'MANUAL_HOLD' && status?.manual_hold_until;

  let graceFraction = 0;
  let stateDetail = 'Waiting for the master';
  if (status) {
    if (isGrace && status.grace_deadline) {
      const deadline = new Date(status.grace_deadline).getTime();
      const remaining = Math.max(0, deadline - now);
      const total = Math.max(1, (status.grace_total_s ?? 5) * 1000);
      graceFraction = Math.min(1, Math.max(0, remaining / total));
      const target =
        status.grace_target === 'STREAM'
          ? 'stream'
          : status.grace_target === 'LLM'
            ? 'LLM'
            : status.pending_power === 'suspend'
              ? 'sleep'
              : status.pending_power === 'reboot'
                ? 'restart'
                : status.pending_power === 'poweroff'
                  ? 'power off'
                  : 'switch';
      stateDetail = `${(remaining / 1000).toFixed(1)} s until ${target}`;
    } else if (p === 'MANUAL_HOLD' && status.manual_hold_until) {
      const remain = new Date(status.manual_hold_until).getTime() - now;
      stateDetail = `Held for ${formatRemaining(remain)}`;
    } else if (p === 'WAKING') {
      stateDetail = status.phase ? phaseLabel(status.phase, status) : 'Working on it';
    } else if (p === 'OFFLINE') {
      stateDetail = status.last_error || 'No check-in from the slave';
    } else if (p === 'ERROR') {
      stateDetail = status.last_error || 'Transition failed';
    } else if (p === 'STREAM') {
      stateDetail = status.route_hint ? `Ready on ${status.route_hint}` : 'Wolf is ready for Moonlight';
    } else if (p === 'LLM') {
      stateDetail =
        status.in_flight_llm > 0
          ? `${status.in_flight_llm} request${status.in_flight_llm === 1 ? '' : 's'} in flight`
          : 'Strata is ready';
    } else {
      const age = status.last_input_age_s !== undefined ? `${Math.round(status.last_input_age_s)} s input` : '';
      const target = `Desired ${status.desired_mode.toLowerCase()}`;
      stateDetail = age ? `${target} · ${age}` : target;
    }
  }

  const heroIcon: IconName =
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

  const ringStyle: CSSProperties | undefined = isGrace
    ? { background: `conic-gradient(var(--ktd-accent) ${Math.round(graceFraction * 360)}deg, rgba(255, 255, 255, 0.08) 0deg)` }
    : undefined;

  return (
    <>
      <style>{DECKY_CSS}</style>
      <div className="ktd">
        <div className={`ktd-hero ktd-tone--${tone}`}>
          <div className="ktd-hero__top">
            <div className="ktd-brand">
              <span className="ktd-brand__mark">
                <Icon name="clutch" size={16} />
              </span>
              <span className="ktd-brand__name">KYTKIN</span>
            </div>
            <span className={`ktd-pill ktd-pill--${connection}`}>
              {isBusy ? <span className="ktd-spinner" /> : <span className="ktd-pill__dot" />}
              {isBusy ? 'Working' : CONNECTION_LABEL[connection]}
            </span>
          </div>
          <div className="ktd-hero__main">
            <div className="ktd-hero__copy">
              <div className="ktd-hero__eyebrow">{status ? 'Machine state' : 'Link status'}</div>
              <div className="ktd-hero__title">{status ? PRESENCE_LABEL[status.presence] : CONNECTION_LABEL[connection]}</div>
              <div className="ktd-hero__detail">{stateDetail}</div>
            </div>
            <div className={`ktd-orb ${isWaking ? 'is-spinning' : ''}`}>
              <span className="ktd-orb__glow" aria-hidden="true" />
              <span className="ktd-orb__ring" style={ringStyle} aria-hidden="true" />
              <span className="ktd-orb__core">
                <Icon name={heroIcon} size={24} />
              </span>
            </div>
          </div>
          {(isGrace || isWaking) && (
            <div className={`ktd-progress ${isWaking && !isGrace ? 'is-indeterminate' : ''}`} aria-hidden="true">
              <span
                className="ktd-progress__fill"
                style={isGrace ? { width: `${Math.round(graceFraction * 100)}%` } : undefined}
              />
            </div>
          )}
          {status && (
            <div className="ktd-chips">
              <span className="ktd-chip">
                <b>DESIRED</b>
                {status.desired_mode}
              </span>
              {status.last_input_age_s !== undefined && (
                <span className="ktd-chip">
                  <b>INPUT</b>
                  {Math.round(status.last_input_age_s)} s
                </span>
              )}
              {status.last_seen && (
                <span className="ktd-chip">
                  <b>SEEN</b>
                  {formatTime(status.last_seen)}
                </span>
              )}
              {p === 'STREAM' && status.route_hint && (
                <span className="ktd-chip ktd-chip--accent">
                  <b>ADDRESS</b>
                  {status.route_hint}
                </span>
              )}
            </div>
          )}
        </div>

        {connection === 'offline' && (
          <div className="ktd-card ktd-card--alert ktd-tone--red">
            <div className="ktd-card__head">
              <span className="ktd-card__icon">
                <Icon name="warn" size={18} />
              </span>
              <div>
                <div className="ktd-card__title">Master unreachable</div>
                <div className="ktd-card__sub">Retrying while showing the last known state.</div>
              </div>
            </div>
          </div>
        )}

        {status?.last_error && (
          <div className="ktd-card ktd-card--alert ktd-tone--red">
            <div className="ktd-card__head">
              <span className="ktd-card__icon">
                <Icon name="warn" size={18} />
              </span>
              <div>
                <div className="ktd-card__title">Last error</div>
                <div className="ktd-card__sub">{status.last_error}</div>
              </div>
            </div>
          </div>
        )}

        {error && (
          <div className="ktd-card ktd-card--alert ktd-tone--red">
            <div className="ktd-card__head">
              <span className="ktd-card__icon">
                <Icon name="warn" size={18} />
              </span>
              <div>
                <div className="ktd-card__title">Action failed</div>
                <div className="ktd-card__sub">{error}</div>
              </div>
            </div>
          </div>
        )}

        {conflict && (
          <div className="ktd-card ktd-card--alert ktd-tone--red">
            <div className="ktd-card__head">
              <span className="ktd-card__icon">
                <Icon name="warn" size={18} />
              </span>
              <div>
                <div className="ktd-card__title">
                  {conflict.kind === 'mode' ? 'Switch blocked' : 'Power action blocked'}
                </div>
                <div className="ktd-card__sub">{conflict.message}</div>
              </div>
            </div>
            <div className="ktd-grid">
              {(conflict.code === 'desktop_active' || conflict.code === 'session_active') && (
                <ActionTile
                  wide
                  tone="amber"
                  icon="warn"
                  label="Switch with warning"
                  hint="Short cancel countdown, no extra dialog"
                  disabled={isBusy}
                  onClick={() => requestGrace(conflict)}
                />
              )}
              <ActionTile
                wide
                tone="steel"
                icon="close"
                label="Dismiss"
                disabled={isBusy}
                onClick={() => setConflict(null)}
              />
            </div>
          </div>
        )}

        {isManualHold && (
          <div className="ktd-card ktd-tone--red">
            <div className="ktd-card__head">
              <span className="ktd-card__icon">
                <Icon name="shield" size={18} />
              </span>
              <div>
                <div className="ktd-card__title">Manual hold</div>
                <div className="ktd-card__sub">Automatic and grace switches are paused until the hold expires.</div>
              </div>
            </div>
          </div>
        )}

        <div className="ktd-section">
          <span className="ktd-section__title">Quick actions</span>
          {status && <span className="ktd-section__meta">{status.desired_mode}</span>}
        </div>
        <div className="ktd-grid">
          {isGrace && (
            <ActionTile
              wide
              tone="red"
              icon="close"
              label="Cancel switch"
              hint="Stop the countdown and activate manual hold"
              disabled={isBusy}
              onClick={() => void cancelGrace()}
            />
          )}
          {canWake && (
            <ActionTile
              wide
              tone="amber"
              icon="power"
              label="Wake machine"
              hint="Send Wake-on-LAN and boot to the desktop"
              disabled={isBusy}
              onClick={() => void actMode('DESKTOP', 'none')}
            />
          )}
          {canReturn && (
            <ActionTile
              wide
              tone="amber"
              icon="monitor"
              label="Return to desktop"
              hint={p === 'STREAM' ? 'Or hold Esc / Select for 3 s on the host' : 'Stop the active session and restore the local desktop'}
              disabled={isBusy}
              onClick={() => void actMode('DESKTOP', 'none')}
            />
          )}
          {p === 'STREAM' && (
            <ActionTile
              wide
              tone="sage"
              icon="launch"
              label="Launch Moonlight"
              hint={status?.route_hint ? `Connect to ${status.route_hint}` : 'Open Moonlight to connect'}
              disabled={isBusy}
              onClick={() => void launch()}
            />
          )}
          <ActionTile
            tone="sage"
            icon="stream"
            label="Start stream"
            hint="Wolf + Moonlight"
            disabled={streamDisabled}
            onClick={() => void actMode('STREAM', 'none')}
          />
          <ActionTile
            tone="teal"
            icon="chip"
            label="Start LLM"
            hint="Strata on GPU"
            disabled={llmDisabled}
            onClick={() => void actMode('LLM', 'none')}
          />
          <ActionTile
            tone="steel"
            icon="moon"
            label="Sleep"
            hint="Suspend machine"
            disabled={sleepDisabled}
            onClick={() => void actPower('suspend', 'none')}
          />
          <ActionTile
            tone="amber"
            icon="restart"
            label="Restart"
            hint="Reboot machine"
            disabled={isBusy || p === 'SLEEP' || p === 'OFFLINE'}
            onClick={() => void actPower('reboot', 'none')}
          />
        </div>

        {p === 'LLM' && status && (
          <div className="ktd-card ktd-tone--teal">
            <div className="ktd-card__head">
              <span className="ktd-card__icon">
                <Icon name="chip" size={18} />
              </span>
              <div>
                <div className="ktd-card__title">OpenAI endpoint</div>
                <div className="ktd-card__sub">
                  {status.in_flight_llm > 0 ? `${status.in_flight_llm} in flight` : 'Ready'}
                </div>
              </div>
            </div>
            <code className="ktd-code">{cfg.baseUrl.replace(/\/+$/, '')}/v1</code>
          </div>
        )}

        <div className={`ktd-card ktd-recovery ktd-tone--steel ${recoveryOpen ? 'is-open' : ''}`}>
          <Focusable
            className="ktd-recovery__toggle"
            focusClassName="ktd-tile--focus"
            onActivate={() => setRecoveryOpen((v) => !v)}
            onClick={() => setRecoveryOpen((v) => !v)}
            role="button"
            aria-expanded={recoveryOpen}
          >
            <span className="ktd-recovery__icon">
              <Icon name="shield" size={18} />
            </span>
            <span className="ktd-recovery__text">
              <span className="ktd-card__title">Recovery &amp; overrides</span>
              <span className="ktd-card__sub">Force a switch or power action</span>
            </span>
            <span className={`ktd-chevron ${recoveryOpen ? 'is-open' : ''}`}>
              <Icon name="chevron" size={18} />
            </span>
          </Focusable>
          {recoveryOpen && (
            <div className="ktd-recovery__body">
              <div className="ktd-grid ktd-grid--force">
                <ActionTile
                  tone="red"
                  icon="monitor"
                  label="Force desktop"
                  disabled={isBusy || p === 'DESKTOP_ACTIVE' || p === 'DESKTOP_IDLE'}
                  onClick={() => askForce('desktop', () => void actMode('DESKTOP', 'hard'))}
                />
                <ActionTile
                  tone="red"
                  icon="stream"
                  label="Force stream"
                  disabled={isBusy || p === 'STREAM'}
                  onClick={() => askForce('stream', () => void actMode('STREAM', 'hard'))}
                />
                <ActionTile
                  tone="red"
                  icon="chip"
                  label="Force LLM"
                  disabled={isBusy || p === 'LLM'}
                  onClick={() => askForce('LLM', () => void actMode('LLM', 'hard'))}
                />
                <ActionTile
                  tone="red"
                  icon="moon"
                  label="Force sleep"
                  disabled={isBusy || p === 'SLEEP'}
                  onClick={() => askForce('sleep', () => void actPower('suspend', 'hard'))}
                />
                <ActionTile
                  tone="red"
                  icon="restart"
                  label="Force restart"
                  disabled={isBusy || p === 'SLEEP'}
                  onClick={() => askForce('restart', () => void actPower('reboot', 'hard'))}
                />
                <ActionTile
                  tone="red"
                  icon="power"
                  label="Force power off"
                  disabled={isBusy}
                  onClick={() => askForce('power off', () => void actPower('poweroff', 'hard'))}
                />
              </div>
            </div>
          )}
        </div>

        <ActionTile
          wide
          tone="steel"
          icon="settings"
          label="Connection settings"
          hint={cfg.baseUrl}
          onClick={() => {
            setUrl(cfg.baseUrl);
            setToken(cfg.token);
            setEditing(true);
          }}
        />
      </div>
    </>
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
