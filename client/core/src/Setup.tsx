import { useState } from 'react';
import type { ClientConfig } from './types';

interface Props {
  initial?: ClientConfig | null;
  title?: string;
  message?: string;
  /** When set, the Hub URL is fixed by the page origin and only the token is asked. */
  fixedUrl?: string;
  onSave: (cfg: ClientConfig) => void;
  onCancel?: () => void;
}

export function Setup({ initial, title = 'Connect to Kytkin Hub', message, fixedUrl, onSave, onCancel }: Props) {
  const [baseUrl, setBaseUrl] = useState(initial?.baseUrl ?? '');
  const [token, setToken] = useState(initial?.token ?? '');
  const [error, setError] = useState<string | null>(null);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const url = (fixedUrl ?? baseUrl).trim().replace(/\/+$/, '');
    if (/[<>]/.test(url) || url.includes('HUB-ADDRESS') || url.includes('HUB-URL')) {
      setError('Replace the <...> placeholder with the real Hub URL.');
      return;
    }
    if (!/^https?:\/\/\S+$/i.test(url)) {
      setError('Enter a full http:// or https:// URL.');
      return;
    }
    if (/[<>]/.test(token) || token.includes('TOKEN')) {
      setError('Replace the <TOKEN> placeholder with the real access token.');
      return;
    }
    if (!token.trim()) {
      setError('Enter the access token.');
      return;
    }
    setError(null);
    onSave({ baseUrl: url, token: token.trim() });
  };

  return (
    <main className="kt-app kt-setup">
      <div className="kt-setup__card kt-panel">
        <p className="kt-setup__eyebrow">Kytkin</p>
        <h1 className="kt-setup__title">{title}</h1>
        {message && (
          <p className="kt-alert kt-alert--inline" role="alert">
            {message}
          </p>
        )}
        <form className="kt-form" onSubmit={submit} noValidate>
          {fixedUrl ? (
            <p className="kt-copy kt-small">
              Hub: <code className="kt-inline-code">{fixedUrl}</code>
            </p>
          ) : (
            <label className="kt-field">
              <span className="kt-field__label">Hub URL</span>
              <input
                className="kt-input"
                type="url"
                inputMode="url"
                autoComplete="url"
                spellCheck={false}
                placeholder="http://<HUB-ADDRESS>:8788"
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
                required
              />
            </label>
          )}
          <label className="kt-field">
            <span className="kt-field__label">Access token</span>
            <input
              className="kt-input"
              type="password"
              autoComplete="current-password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              required
            />
          </label>
          {error && (
            <p className="kt-alert" role="alert">
              {error}
            </p>
          )}
          <div className="kt-actions">
            <button type="submit" className="kt-btn kt-btn--primary">
              Save connection
            </button>
            {onCancel && (
              <button type="button" className="kt-btn" onClick={onCancel}>
                Cancel
              </button>
            )}
          </div>
        </form>
        <p className="kt-copy kt-muted">The connection settings are stored only on this device.</p>
      </div>
    </main>
  );
}
