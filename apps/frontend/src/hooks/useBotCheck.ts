import { useCallback, useEffect, useState } from 'react';
import { apiClient } from '@/services/apiClient';

interface TurnstileOptions {
  sitekey: string;
  appearance?: 'always' | 'execute' | 'interaction-only';
  callback?: (token: string) => void;
  'expired-callback'?: () => void;
  'error-callback'?: () => void;
}

declare global {
  interface Window {
    turnstile?: {
      render: (el: HTMLElement, options: TurnstileOptions) => string;
      reset: (widgetId: string) => void;
      remove: (widgetId: string) => void;
    };
  }
}

const SCRIPT_URL = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit';

// The site key comes from the API, so turning the check on or off needs no frontend rebuild.
// '' means the check is off.
let siteKeyRequest: Promise<string> | null = null;
function loadSiteKey(): Promise<string> {
  siteKeyRequest ??= apiClient
    .get<{ site_key?: string }>('/auth/bot-check')
    .then((res) => res.data?.site_key ?? '')
    .catch(() => {
      siteKeyRequest = null; // ask again next time
      return '';
    });
  return siteKeyRequest;
}

let scriptRequest: Promise<void> | null = null;
function loadScript(): Promise<void> {
  if (window.turnstile) return Promise.resolve();
  scriptRequest ??= new Promise<void>((resolve, reject) => {
    const script = document.createElement('script');
    script.src = SCRIPT_URL;
    script.async = true;
    script.onload = () => resolve();
    script.onerror = () => {
      scriptRequest = null;
      script.remove();
      reject(new Error('Turnstile did not load'));
    };
    document.head.appendChild(script);
  });
  return scriptRequest;
}

export interface BotCheck {
  /** Where the check draws itself; it stays invisible unless Cloudflare needs the person to click. */
  setElement: (el: HTMLDivElement | null) => void;
  /** The token to send with the request ('' while waiting, or when the check is off). */
  token: string;
  /** True once a request can be sent: the check passed, or it's off. */
  ready: boolean;
  /** True when the check couldn't load or run. */
  failed: boolean;
  /** Get a fresh token: each one works for a single request. */
  reset: () => void;
}

/**
 * Cloudflare Turnstile's invisible bot check, for forms that create accounts or send email.
 * Render <BotCheckWidget check={...} /> inside the form, wait for `ready`, send `token`,
 * and call `reset()` after every attempt.
 */
export function useBotCheck(): BotCheck {
  const [siteKey, setSiteKey] = useState<string | null>(null); // null while asking the API
  const [element, setElement] = useState<HTMLDivElement | null>(null);
  const [widgetId, setWidgetId] = useState<string | null>(null);
  const [token, setToken] = useState('');
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let alive = true;
    void loadSiteKey().then((key) => {
      if (alive) setSiteKey(key);
    });
    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    if (!siteKey || !element) return;
    let alive = true;
    let id: string | null = null;
    loadScript()
      .then(() => {
        if (!alive || !window.turnstile) return;
        id = window.turnstile.render(element, {
          sitekey: siteKey,
          appearance: 'interaction-only',
          callback: (t) => {
            setToken(t);
            setFailed(false);
          },
          'expired-callback': () => setToken(''),
          'error-callback': () => {
            setToken('');
            setFailed(true);
          },
        });
        setWidgetId(id);
      })
      .catch(() => {
        if (alive) setFailed(true);
      });
    return () => {
      alive = false;
      if (id && window.turnstile) window.turnstile.remove(id);
      setWidgetId(null);
      setToken('');
    };
  }, [siteKey, element]);

  const reset = useCallback(() => {
    setToken('');
    if (widgetId && window.turnstile) window.turnstile.reset(widgetId);
  }, [widgetId]);

  return {
    setElement,
    token,
    ready: siteKey === '' || token !== '',
    failed: !!siteKey && failed,
    reset,
  };
}
