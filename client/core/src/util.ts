import type { Phase, Presence, Status } from './types';

export type Tone = 'amber' | 'sage' | 'teal' | 'steel' | 'red';

export const PRESENCE_LABEL: Record<Presence, string> = {
  SLEEP: 'Sleeping',
  WAKING: 'Waking',
  DESKTOP_ACTIVE: 'Desktop active',
  DESKTOP_IDLE: 'Desktop idle',
  STREAM: 'Stream',
  LLM: 'LLM',
  GRACE_COUNTDOWN: 'Grace countdown',
  MANUAL_HOLD: 'Manual hold',
  OFFLINE: 'Offline',
  ERROR: 'Error',
};

export function toneFor(p: Presence): Tone {
  switch (p) {
    case 'STREAM':
      return 'sage';
    case 'LLM':
      return 'teal';
    case 'GRACE_COUNTDOWN':
    case 'MANUAL_HOLD':
    case 'ERROR':
      return 'red';
    case 'DESKTOP_ACTIVE':
    case 'WAKING':
      return 'amber';
    default:
      return 'steel';
  }
}

export const PHASE_LABEL: Record<Phase, string> = {
  'wol-sent': 'Wake packet sent',
  'host-booting': 'Host booting',
  'unloading-desktop': 'Closing desktop',
  'starting-wolf': 'Starting Wolf',
  'starting-strata': 'Starting Strata',
  'stopping-stream': 'Stopping stream',
  'stopping-strata': 'Stopping Strata',
  suspending: 'Suspending',
  'powering-off': 'Powering off',
  rebooting: 'Restarting',
};

export function phaseStep(phase?: Phase): number {
  switch (phase) {
    case 'wol-sent':
      return 0;
    case 'host-booting':
    case 'unloading-desktop':
    case 'stopping-stream':
    case 'stopping-strata':
      return 1;
    case 'starting-wolf':
    case 'starting-strata':
    case 'suspending':
    case 'powering-off':
    case 'rebooting':
      return 2;
    default:
      return 2;
  }
}

export function phaseLabel(phase?: Phase, status?: Status): string {
  if (!phase) return 'Working';
  if (status?.desired_mode === 'SLEEP' && (phase === 'unloading-desktop' || phase === 'stopping-stream' || phase === 'stopping-strata')) {
    return 'Releasing the machine';
  }
  return PHASE_LABEL[phase] ?? phase;
}

export function formatTime(iso?: string): string {
  if (!iso) return '--:--:--';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '--:--:--';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

export function formatAge(seconds?: number): string {
  if (seconds === undefined || seconds === null) return 'unknown';
  if (seconds < 2) return 'just now';
  if (seconds < 60) return `${Math.round(seconds)} s ago`;
  if (seconds < 3600) return `${Math.round(seconds / 60)} min ago`;
  return `${Math.round(seconds / 3600)} h ago`;
}

export function formatRemaining(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000));
  const m = Math.floor(s / 60);
  const r = s % 60;
  return `${m}:${String(r).padStart(2, '0')}`;
}

export function targetLabel(status: Status): string {
  if (status.pending_power === 'suspend') return 'Suspend';
  if (status.pending_power === 'poweroff') return 'Power off';
  if (status.pending_power === 'reboot') return 'Restart';
  if (status.grace_target === 'STREAM') return 'Stream';
  if (status.grace_target === 'LLM') return 'LLM';
  return status.desired_mode === 'DESKTOP' ? 'Desktop' : status.desired_mode;
}

export function desiredLabel(status: Status): string {
  if (status.pending_power === 'suspend') return 'suspending';
  if (status.pending_power === 'poweroff') return 'powering off';
  switch (status.desired_mode) {
    case 'STREAM':
      return 'stream';
    case 'LLM':
      return 'LLM';
    case 'SLEEP':
      return 'sleep';
    default:
      return 'desktop';
  }
}

export function isSteady(p: Presence): boolean {
  return p === 'SLEEP' || p === 'STREAM' || p === 'LLM' || p === 'DESKTOP_ACTIVE' || p === 'DESKTOP_IDLE';
}
