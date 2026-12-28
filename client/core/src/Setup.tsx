import { useState } from 'react';
import type { ClientConfig } from './types';

interface Props {
  initial?: ClientConfig | null;
  title?: string;
  message?: string;
  onSave: (cfg: ClientConfig) => void;
  onCancel?: () => void;
}

export function Setup({ initial, title = 'Connect to master', message, onSave, onCancel }: Props) {
  const [baseUrl, setBaseUrl] = useState(initial?.baseUrl ?? '');
  const [token, setToken] = useState(initial?.token ?? '');
  const [error, setError] = useState<string | null>(null);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const url = baseUrl.trim().replace(/\/+$/, '');
    if (!/^https?:\/\/\S+$/i.test(url)) {
      setError('Enter a full http:// or https:// URL.');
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
    <main className="wc-app wc-setup">
      <div className="wc-setup__card wc-panel">
        <p className="wc-setup__eyebrow">Wolf Control</p>
        <h1 className="wc-setup__title">{title}</h1>
        {message && (
          <p className="wc-alert wc-alert--inline" role="alert">
            {message}
          </p>
        )}
        <form className="wc-form" onSubmit={submit} noValidate>
          <label className="wc-field">
            <span className="wc-field__label">Master URL</span>
            <input
              className="wc-input"
              type="url"
              inputMode="url"
              autoComplete="url"
              spellCheck={false}
              placeholder="http://100.64.0.10:8787"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              required
            />
          </label>
          <label className="wc-field">
            <span className="wc-field__label">Access token</span>
            <input
              className="wc-input"
              type="password"
              autoComplete="current-password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              required
            />
          </label>
          {error && (
            <p className="wc-alert" role="alert">
              {error}
            </p>
          )}
          <div className="wc-actions">
            <button type="submit" className="wc-btn wc-btn--primary">
              Save connection
            </button>
            {onCancel && (
              <button type="button" className="wc-btn" onClick={onCancel}>
                Cancel
              </button>
            )}
          </div>
        </form>
        <p className="wc-copy wc-muted">The connection settings are stored only on this device.</p>
      </div>
    </main>
  );
}
