export type Presence = 'ONLINE' | 'WAKING' | 'SLEEP' | 'OFFLINE';
export type PowerAction = 'wake' | 'suspend' | 'reboot' | 'poweroff';

export interface Inhibitor {
  kind: string;
  detail?: string;
}

export interface Endpoint {
  label: string;
  url?: string;
  value?: string;
}

export interface NodeAddress {
  interface?: string;
  address: string;
  kind?: string;
}

export interface ServiceStatus {
  name: string;
  title?: string;
  description?: string;
  icon?: string;
  version?: string;
  installed: boolean;
  enabled: boolean;
  state: string;
  health?: string;
  error?: string;
  compose?: string;
  env?: string;
  endpoints?: Endpoint[];
}

export interface CatalogInput {
  key: string;
  label: string;
  description?: string;
  type?: string;
  default?: string;
  required?: boolean;
}

export interface CatalogEntry {
  name: string;
  title: string;
  description?: string;
  icon?: string;
  version?: string;
  inputs?: CatalogInput[];
  requires?: string[];
  installed: boolean;
}

export interface Status {
  presence: Presence;
  state_version: number;
  last_seen?: string;
  last_error?: string;
  inhibitors: Inhibitor[];
  services: ServiceStatus[];
  phase?: string;
  route_hint?: string;
  wake_deadline?: string;
  node_mac?: string;
  node_hostname?: string;
  node_addresses?: NodeAddress[];
  hub_version?: string;
  node_version?: string;
}

export interface UpdateStatus {
  hub_version: string;
  node_version?: string;
  latest_version?: string;
  hub_update_available: boolean;
  node_update_available: boolean;
  release_url?: string;
  checked_at?: string;
  error?: string;
  hub_update_command?: string;
  node_update_command?: string;
}

export interface TimelineEntry {
  id: number;
  time: string;
  kind: string;
  message: string;
}

export interface ActionResponse {
  ok: boolean;
  message?: string;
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
