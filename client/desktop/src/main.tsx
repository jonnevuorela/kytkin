import React from 'react';
import { createRoot } from 'react-dom/client';
import { WolfControlApp, copyTextFallback, type PlatformAdapter } from '@wolf-control/core';
import './main.css';

interface WolfBridge {
  openExternal(url: string): Promise<void>;
  copyText(text: string): Promise<void>;
  notify(title: string, body: string): void;
}

declare global {
  interface Window {
    wolf?: WolfBridge;
  }
}

const desktopAdapter: PlatformAdapter = {
  name: 'desktop',
  launchMoonlight(target?: string) {
    const url = target && /^[a-z][a-z0-9+.-]*:/i.test(target) ? target : 'moonlight://';
    return window.wolf?.openExternal(url);
  },
  copyText(text: string) {
    return window.wolf ? window.wolf.copyText(text) : copyTextFallback(text);
  },
  notify(title: string, body: string) {
    window.wolf?.notify(title, body);
  },
};

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <WolfControlApp adapter={desktopAdapter} />
  </React.StrictMode>,
);
