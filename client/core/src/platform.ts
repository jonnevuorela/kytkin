export interface PlatformAdapter {
  name: 'web' | 'desktop' | 'decky';
  /** True when the UI is served by the Hub itself (same-origin web/PWA). */
  sameOrigin?: boolean;
  /** Launch Moonlight or hand the user a usable connection address. */
  launchMoonlight(target?: string): void | Promise<void>;
  copyText(text: string): Promise<void>;
  notify?(title: string, body: string): void;
}

export async function copyTextFallback(text: string): Promise<void> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // fall through to the selection-based fallback
    }
  }
  const el = document.createElement('textarea');
  el.value = text;
  el.setAttribute('readonly', '');
  el.style.position = 'fixed';
  el.style.opacity = '0';
  document.body.appendChild(el);
  el.select();
  const ok = document.execCommand('copy');
  el.remove();
  if (!ok) throw new Error('Clipboard is unavailable');
}

export const browserAdapter: PlatformAdapter = {
  name: 'web',
  sameOrigin: true,
  async launchMoonlight(target?: string) {
    if (target && /^[a-z][a-z0-9+.-]*:/i.test(target)) {
      window.location.href = target;
      return;
    }
    if (target) await copyTextFallback(target);
  },
  copyText: copyTextFallback,
  notify(title, body) {
    if ('Notification' in window && Notification.permission === 'granted') {
      new Notification(title, { body });
    }
  },
};
