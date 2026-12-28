import { useEffect } from 'react';
import { callable, definePlugin } from '@decky/api';
import { WolfControlApp, type PlatformAdapter } from '@wolf-control/core/ui';
import themeCss from 'virtual:wolf-theme.css';

interface MoonlightResult {
  ok: boolean;
  error?: string;
}

const launchMoonlight = callable<[], MoonlightResult>('launch_moonlight');

const deckyAdapter: PlatformAdapter = {
  name: 'decky',
  async launchMoonlight() {
    const result = await launchMoonlight();
    if (!result.ok) {
      throw new Error(result.error ?? 'Moonlight could not be launched');
    }
  },
  async copyText(text: string) {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // Clipboard access is restricted in some Game Mode contexts.
    }
  },
};

function WolfIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true">
      <circle cx="12" cy="12" r="8" fill="none" stroke="#e08a3c" strokeWidth="2" strokeDasharray="2 2.2" />
      <circle cx="12" cy="12" r="3" fill="none" stroke="#9aa3ae" strokeWidth="1.5" />
    </svg>
  );
}

function Content() {
  useEffect(() => {
    const style = document.createElement('style');
    style.dataset.wolfControl = 'theme';
    style.textContent = themeCss;
    document.head.appendChild(style);
    return () => {
      style.remove();
    };
  }, []);

  return (
    <div className="wc-decky-root">
      <WolfControlApp adapter={deckyAdapter} embedded />
    </div>
  );
}

export default definePlugin(() => ({
  name: 'Wolf Control',
  titleView: <div>Wolf Control</div>,
  content: <Content />,
  icon: <WolfIcon />,
}));
