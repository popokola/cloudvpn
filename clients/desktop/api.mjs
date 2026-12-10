const defaultOrigin = 'https://apicloudvpn.c6x.dev';
const sessionName = /^cvpn-[a-z0-9-]{1,58}$/;

export class CloudVPNAPI {
  #origin;
  #cookie = '';

  constructor(origin = defaultOrigin) {
    const url = new URL(origin);
    if (url.protocol !== 'https:' || url.origin !== origin) {
      throw new Error('L’API CloudVPN doit utiliser une origine HTTPS.');
    }
    this.#origin = url.origin;
  }

  async #request(path, {method = 'GET', body} = {}) {
    const headers = {};
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (this.#cookie) headers.Cookie = this.#cookie;

    const response = await fetch(this.#origin + '/api' + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(15000)
    });
    if (response.status === 401) this.#cookie = '';
    if (!response.ok) {
      const type = response.headers.get('content-type') || '';
      const message = type.startsWith('text/plain') ? (await response.text()).trim() : '';
      throw new Error(response.status === 401 && path !== '/login'
        ? 'Ta connexion a expiré.'
        : message || `L’API CloudVPN a répondu HTTP ${response.status}.`);
    }
    return response;
  }

  async login(email, password) {
    if (typeof email !== 'string' || typeof password !== 'string' || email.length > 254 || password.length > 256) {
      throw new Error('Identifiants invalides.');
    }
    const response = await this.#request('/login', {method: 'POST', body: {email, password}});
    const cookie = response.headers.getSetCookie().map(value => value.split(';', 1)[0])
      .find(value => /^__Host-cloudvpn=[0-9a-f]+$/.test(value));
    if (!cookie) throw new Error('L’API n’a pas émis de session CloudVPN.');
    const account = await response.json();
    this.#cookie = cookie;
    return account;
  }

  async sessions() {
    return (await this.#request('/sessions')).json();
  }

  async profile(name) {
    if (typeof name !== 'string' || !sessionName.test(name)) {
      throw new Error('Session CloudVPN invalide.');
    }
    const response = await this.#request('/sessions/' + name + '/config');
    if (response.headers.get('content-type') !== 'application/octet-stream') {
      throw new Error('Profil WireGuard invalide.');
    }
    return response.text();
  }

  async logout() {
    try {
      if (this.#cookie) await this.#request('/logout', {method: 'POST'});
    } finally {
      this.#cookie = '';
    }
  }
}
