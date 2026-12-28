import React from 'react';
import { createRoot } from 'react-dom/client';
import { WolfControlApp, browserAdapter } from '@wolf-control/core';
import './main.css';

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <WolfControlApp adapter={browserAdapter} />
  </React.StrictMode>,
);

if (import.meta.env.PROD && 'serviceWorker' in navigator && /^https?:$/.test(window.location.protocol)) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch(() => {});
  });
}
