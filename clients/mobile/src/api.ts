const origin = (process.env.EXPO_PUBLIC_API_ORIGIN || 'https://apicloudvpn.c6x.dev').replace(/\/$/, '');

if (!/^https:\/\/[a-z0-9.-]+(?::\d+)?$/i.test(origin)) {
  throw new Error('EXPO_PUBLIC_API_ORIGIN doit être l’origine HTTPS de CloudVPN.');
}

export type Account = {
  id: string;
  email: string;
  first_name: string;
  last_name: string;
};

export type VpnSession = {
  name: string;
  destination: string;
  provider: string;
  status: string;
  expires: string;
  profile?: string;
  attached?: boolean;
  shared?: {
    public?: boolean;
    capacity: number;
    used: number;
    rate_mbps: number;
    ready: boolean;
    my_slot?: number;
    my_ref?: string;
  };
};

export class APIError extends Error {
  constructor(public readonly status: number, message: string) {
    super(message);
  }
}

async function request(path: string, method = 'GET', body?: object): Promise<Response> {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 15000);
  try {
    const response = await fetch(origin + '/api' + path, {
      method,
      credentials: 'include',
      headers: body === undefined ? undefined : {'Content-Type': 'application/json'},
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: controller.signal,
    });
    if (!response.ok) {
      const plain = response.headers.get('content-type')?.startsWith('text/plain');
      const message = plain ? (await response.text()).trim() : '';
      throw new APIError(response.status, message || `L’API a répondu HTTP ${response.status}.`);
    }
    return response;
  } catch (error) {
    if (controller.signal.aborted) throw new Error('Le serveur CloudVPN met trop de temps à répondre.');
    throw error;
  } finally {
    clearTimeout(timeout);
  }
}

export const api = {
  async me(): Promise<Account> {
    return (await request('/me')).json();
  },
  async login(email: string, password: string): Promise<Account> {
    return (await request('/login', 'POST', {email: email.trim(), password})).json();
  },
  async sessions(): Promise<VpnSession[]> {
    return (await request('/sessions?shared=1')).json();
  },
  async membership(session: VpnSession): Promise<void> {
    const path = '/sessions/' + encodeURIComponent(session.name);
    if (session.shared?.my_slot) {
      await request(path + '/peers/' + session.shared.my_slot, 'DELETE', {ref: session.shared.my_ref});
    } else {
      await request(path + '/join', 'POST', {});
    }
  },
  async logout(): Promise<void> {
    await request('/logout', 'POST');
  },
};
