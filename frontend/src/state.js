import {useCallback, useEffect, useRef, useState} from 'react';

const themeKey = 'cloudvpn:theme';
const colorScheme = '(prefers-color-scheme: dark)';
const unauthorized = 'cloudvpn:unauthorized';

function read(key) {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key, value) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Preferences can still be changed for the current page.
  }
}

export function resolveTheme(theme, systemDark) {
  return theme === 'dark' || (theme === 'system' && systemDark) ? 'dark' : 'light';
}

export function useTheme() {
  const [theme, setTheme] = useState(() => {
    const stored = read(themeKey);
    return stored === 'dark' || stored === 'light' ? stored : 'system';
  });
  useEffect(() => {
    const media = matchMedia(colorScheme);
    function apply() {
      document.documentElement.dataset.theme = resolveTheme(theme, media.matches);
    }
    write(themeKey, theme);
    apply();
    if (theme === 'system') {
      media.addEventListener('change', apply);
      return () => media.removeEventListener('change', apply);
    }
  }, [theme]);
  return [theme, setTheme];
}

export function readDraft(userID) {
  let saved = {};
  try {
    saved = JSON.parse(read('cloudvpn:draft:' + userID)) || {};
  } catch {
    // Ignore older or malformed drafts.
  }
  return {
    provider: ['hetzner', 'linode'].includes(saved.provider) ? saved.provider : 'vultr',
    location: typeof saved.location === 'string' ? saved.location : '',
    hours: typeof saved.hours === 'string' ? saved.hours : '2',
    mode: saved.mode === 'local' || saved.mode === 'mobile' ? saved.mode : null
  };
}

export function usePreferences(account, setTheme) {
  const [draft, setDraft] = useState(() => {
    const saved = account.preferences || {};
    const previous = readDraft(account.id);
    return {
      provider: saved.provider || previous.provider,
      location: saved.provider ? saved.location || '' : previous.location,
      hours: saved.hours || previous.hours,
      mode: saved.mode || previous.mode
    };
  });
  const [error, setError] = useState('');
  const pending = useRef(Promise.resolve());
  const connection = useRef(null);
  const initialTheme = account.preferences?.theme;

  useEffect(() => {
    if (initialTheme) setTheme(initialTheme);
  }, [initialTheme, setTheme]);

  useEffect(() => {
    const controller = new AbortController();
    connection.current = controller;
    return () => controller.abort();
  }, []);

  function save(patch) {
    const signal = connection.current?.signal;
    pending.current = pending.current.then(async () => {
      if (signal?.aborted) return;
      try {
        await api('/me/preferences', {method: 'PATCH', body: patch, signal});
        if (!signal?.aborted) setError('');
      } catch (error) {
        if (!signal?.aborted) setError(error.message);
      }
    });
  }

  return {
    draft,
    error,
    setDraft(patch) {
      setDraft(value => ({...value, ...patch}));
      const persisted = {...patch};
      if (persisted.hours !== undefined && !/^\d{1,4}$/.test(persisted.hours)) delete persisted.hours;
      if (Object.keys(persisted).length) save(persisted);
    },
    setTheme(theme) {
      setTheme(theme);
      save({theme});
    }
  };
}

export function readView() {
  return location.hash.slice(1) || 'create';
}

export function allowedView(view, admin) {
  if (['create', 'sessions', 'profile', 'statistics'].includes(view)) return view;
  if (admin && ['attach', 'accounts', 'account-new', 'history', 'balance', 'settings'].includes(view)) return view;
  return 'create';
}

export function useView(admin) {
  const [view, setView] = useState(readView);
  useEffect(() => {
    function sync() { setView(readView()); }
    window.addEventListener('hashchange', sync);
    return () => window.removeEventListener('hashchange', sync);
  }, []);
  return allowedView(view, admin);
}

const apiOrigin = (import.meta.env?.VITE_API_ORIGIN || '').replace(/\/$/, '');

export function apiURL(path) {
  return apiOrigin + '/api' + path;
}

let renewal;

async function renewSession() {
  // Another tab may already have rotated the shared cookies while we waited.
  const check = () => fetch(apiURL('/me'), {credentials: 'include'});
  const current = await check();
  if (current.status !== 401) return current;
  const response = await fetch(apiURL('/web/refresh'), {method: 'POST', credentials: 'include'});
  // Browsers without Web Locks can race another tab. Never clear a newer cookie.
  return response.status === 401 ? check() : response;
}

function refreshOnce() {
  if (!renewal) {
    const locks = globalThis.navigator?.locks;
    const task = locks ? locks.request('cloudvpn-session', renewSession) : renewSession();
    renewal = task.finally(() => { renewal = null; });
  }
  return renewal;
}

export async function api(path, {method = 'GET', body, signal} = {}) {
  const webLogin = path === '/login' || (path === '/me' && method === 'PATCH');
  const request = () => fetch(apiURL(path + (webLogin ? '?client=web' : '')), {
    credentials: 'include',
    method,
    signal,
    headers: body === undefined ? undefined : {'Content-Type': 'application/json'},
    body: body === undefined ? undefined : JSON.stringify(body)
  });
  let response = await request();
  if (response.status === 401 && response.headers.get('X-CloudVPN-Renew') === '1' && !signal?.aborted) {
    const refresh = await refreshOnce();
    signal?.throwIfAborted();
    if (refresh.ok) response = await request();
    else if (refresh.status !== 401) response = refresh.clone();
  }
  if (!response.ok) {
    const message = (await response.text()).trim();
    if (response.status === 401 && path !== '/login' && (path !== '/me' || method !== 'GET')) {
      window.dispatchEvent(new Event(unauthorized));
    }
    throw Object.assign(new Error(message || 'La requête a échoué.'), {status: response.status, retryAfter: Number(response.headers.get('Retry-After'))});
  }
  return response.status === 204 || response.status === 202 ? null : response.json();
}

export function useAccount() {
  const [account, setAccount] = useState(undefined);
  const [error, setError] = useState('');
  const [attempt, retry] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    function expired() {
      setAccount(null);
      setError('Ta connexion a expiré.');
    }
    window.addEventListener(unauthorized, expired);
    api('/me', {signal: controller.signal}).then(setAccount).catch(error => {
      if (controller.signal.aborted) return;
      if (error.status !== 401) setError(error.message);
      setAccount(null);
    });
    return () => {
      controller.abort();
      window.removeEventListener(unauthorized, expired);
    };
  }, [attempt]);
  return {
    account,
    setAccount(next) {
      setError('');
      setAccount(next);
    },
    error,
    retry() {
      setAccount(undefined);
      setError('');
      retry(value => value + 1);
    }
  };
}

export function useQuery(path, poll = 0) {
  const [state, setState] = useState({});
  const [version, setVersion] = useState(0);
  const reload = useCallback(() => setVersion(value => value + 1), []);

  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    let timer;
    setState(current => current.path === path
      ? {...current, pending: true, error: ''}
      : {path, pending: true});
    async function fetchLatest() {
      try {
        const data = await api(path, {signal: controller.signal});
        if (!controller.signal.aborted) setState({path, data, pending: false});
      } catch (error) {
        if (!controller.signal.aborted) {
          setState(current => ({...current, path, pending: false, error: error.message}));
        }
      } finally {
        if (poll && !controller.signal.aborted) timer = setTimeout(fetchLatest, poll);
      }
    }
    fetchLatest();
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [path, poll, version]);

  return state.path === path ? {...state, reload} : {data: undefined, pending: Boolean(path), reload};
}
