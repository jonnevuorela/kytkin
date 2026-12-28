export type Presence =
  | 'SLEEP'
  | 'WAKING'
  | 'DESKTOP_ACTIVE'
  | 'DESKTOP_IDLE'
  | 'STREAM'
  | 'LLM'
  | 'GRACE_COUNTDOWN'
  | 'MANUAL_HOLD'
  | 'OFFLINE'
  | 'ERROR';

export type Mode = 'DESKTOP' | 'STREAM' | 'LLM' | 'SLEEP';
export type Override = 'none' | 'grace' | 'hard';
export type PowerAction = 'suspend' | 'poweroff' | 'reboot';

export type Phase =
  | 'wol-sent'
  | 'host-booting'
  | 'unloading-desktop'
  | 'starting-wolf'
  | 'starting-strata'
  | 'stopping-stream'
  | 'stopping-strata'
  | 'suspending'
  | 'powering-off'
  | 'rebooting';

export interface Inhibitor {
  kind: string;
  detail?: string;
}

export interface Status {
  presence: Presence;
  desired_mode: Mode;
  state_version: number;
  last_seen?: string;
  last_input_age_s?: number;
  inhibitors: Inhibitor[];
  in_flight_llm: number;
  grace_remaining_s?: number;
  grace_total_s?: number;
  grace_deadline?: string;
  grace_target?: Mode;
  manual_hold_until?: string;
  last_error?: string;
  wolf_ready: boolean;
  strata_ready: boolean;
  phase?: Phase;
  pending_power?: PowerAction | 'none';
  route_hint?: string;
}

export interface TimelineEntry {
  id: number;
  time: string;
  kind: string;
  presence?: Presence;
  message: string;
}

export interface ErrorBody {
  code: string;
  message: string;
}

export interface ClientConfig {
  baseUrl: string;
  token: string;
}

export type ConnectionState = 'connecting' | 'online' | 'offline' | 'auth_error';
