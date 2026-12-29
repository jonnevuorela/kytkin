import type {
  ActionResponse,
  CatalogEntry,
  ClientConfig,
  ConnectionState,
  ErrorBody,
  PowerAction,
  Status,
  TimelineEntry,
  UpdateStatus,
} from './types';

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

export interface SubscriptionHandlers {
  onStatus: (status: Status) => void;
  onHistory: (entries: TimelineEntry[]) => void;
  onTimeline: (entry: TimelineEntry) => void;
  onConnection: (state: ConnectionState) => void;
}

function trimBase(baseUrl: string): string {
  return baseUrl.trim().replace(/\/+$/, '');
}

function parseError(body: string, status: number): ApiError {
  try {
    const data = JSON.parse(body) as Partial<ErrorBody>;
    if (data && typeof data.message === 'string') {
      return new ApiError(status, data.code ?? 'error', data.message);
    }
  } catch {
    // not JSON
  }
  return new ApiError(status, 'error', body.trim() || `Request failed (HTTP ${status})`);
}

export class ApiClient {
  private readonly baseUrl: string;
  private readonly token: string;

  constructor(config: ClientConfig) {
    this.baseUrl = trimBase(config.baseUrl);
    this.token = config.token;
  }

  get base(): string {
    return this.baseUrl;
  }

  private async request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    let res: Response;
    try {
      res = await fetch(this.baseUrl + path, {
        method,
        headers: {
          Authorization: `Bearer ${this.token}`,
          ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
        },
        body: body !== undefined ? JSON.stringify(body) : undefined,
        signal,
        cache: 'no-store',
      });
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') throw err;
      throw new ApiError(0, 'network', 'Kytkin Hub is unreachable');
    }
    const text = await res.text();
    if (!res.ok) throw parseError(text, res.status);
    if (!text) return undefined as T;
    return JSON.parse(text) as T;
  }

  getStatus(): Promise<Status> {
    return this.request<Status>('GET', '/api/v1/status');
  }

  getTimeline(): Promise<TimelineEntry[]> {
    return this.request<TimelineEntry[]>('GET', '/api/v1/timeline');
  }

  getStore(): Promise<CatalogEntry[]> {
    return this.request<CatalogEntry[]>('GET', '/api/v1/store');
  }

  getUpdate(): Promise<UpdateStatus> {
    return this.request<UpdateStatus>('GET', '/api/v1/update');
  }

  requestPower(action: PowerAction, reason?: string): Promise<Status> {
    return this.request<Status>('POST', '/api/v1/power', { action, ...(reason ? { reason } : {}) });
  }

  serviceAction(name: string, action: 'start' | 'stop' | 'restart'): Promise<Status> {
    return this.request<Status>('POST', `/api/v1/services/${encodeURIComponent(name)}/${action}`);
  }

  epicLoginLink(name: string): Promise<{ url: string }> {
    return this.request<{ url: string }>('POST', `/api/v1/services/${encodeURIComponent(name)}/epic-login/link`);
  }

  epicLoginComplete(name: string, url: string): Promise<ActionResponse> {
    return this.request<ActionResponse>('POST', `/api/v1/services/${encodeURIComponent(name)}/epic-login/complete`, { url });
  }

  killWolfApps(name: string): Promise<ActionResponse> {
    return this.request<ActionResponse>('POST', `/api/v1/services/${encodeURIComponent(name)}/kill-apps`);
  }

  installService(name: string): Promise<Status> {
    return this.request<Status>('POST', `/api/v1/store/${encodeURIComponent(name)}/install`);
  }

  uninstallService(name: string): Promise<Status> {
    return this.request<Status>('DELETE', `/api/v1/services/${encodeURIComponent(name)}`);
  }

  saveService(name: string, compose: string, env: string): Promise<Status> {
    return this.request<Status>('PUT', `/api/v1/services/${encodeURIComponent(name)}`, { compose, env });
  }

  createService(name: string, compose: string, env: string): Promise<Status> {
    return this.request<Status>('POST', '/api/v1/services', { name, compose, env });
  }

  /** SSE via fetch so the Authorization header can be sent. */
  subscribe(handlers: SubscriptionHandlers): () => void {
    let stopped = false;
    let controller: AbortController | null = null;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;

    const handleBlock = (raw: string) => {
      let event = 'message';
      const data: string[] = [];
      for (const line of raw.split('\n')) {
        if (line.startsWith(':')) continue;
        if (line.startsWith('event:')) event = line.slice(6).trim();
        else if (line.startsWith('data:')) data.push(line.slice(5).trimStart());
      }
      if (data.length === 0) return;
      const payload = data.join('\n');
      try {
        if (event === 'status') handlers.onStatus(JSON.parse(payload) as Status);
        else if (event === 'history') handlers.onHistory(JSON.parse(payload) as TimelineEntry[]);
        else if (event === 'timeline') handlers.onTimeline(JSON.parse(payload) as TimelineEntry);
      } catch {
        // ignore malformed frames
      }
    };

    const connect = async () => {
      if (stopped) return;
      controller = new AbortController();
      handlers.onConnection(attempt === 0 ? 'connecting' : 'offline');
      let authFailed = false;
      try {
        const res = await fetch(this.baseUrl + '/api/v1/events', {
          headers: { Authorization: `Bearer ${this.token}`, Accept: 'text/event-stream' },
          signal: controller.signal,
          cache: 'no-store',
        });
        if (res.status === 401) {
          authFailed = true;
          handlers.onConnection('auth_error');
          return;
        }
        if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`);
        attempt = 0;
        handlers.onConnection('online');
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
          let idx: number;
          while ((idx = buffer.indexOf('\n\n')) >= 0) {
            const block = buffer.slice(0, idx);
            buffer = buffer.slice(idx + 2);
            handleBlock(block);
          }
        }
      } catch (err) {
        if (stopped || (err instanceof DOMException && err.name === 'AbortError')) return;
      }
      if (stopped || authFailed) return;
      handlers.onConnection('offline');
      const delay = Math.min(15000, 1000 * 2 ** Math.min(attempt, 4));
      attempt += 1;
      timer = setTimeout(() => {
        void connect();
      }, delay);
    };

    void connect();
    return () => {
      stopped = true;
      if (timer) clearTimeout(timer);
      controller?.abort();
    };
  }
}
