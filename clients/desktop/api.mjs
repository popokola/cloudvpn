const defaultOrigin = 'https://apicloudvpn.c6x.dev';
const sessionName = /^cvpn-[a-z0-9-]{1,58}$/;
const sessionCookie = /^__Host-cloudvpn=[0-9a-f]+$/;

const refreshToken = /^[0-9a-f]{64}$/;

export class CloudVPNAPI {
  #origin;
  #savedSession;
  #network;
  #session = null;
  #renewing = null;

  constructor(origin = defaultOrigin, savedSession, network) {
    this.#network = network;
    const url = new URL(origin);
    if (url.protocol !== 'https:' || url.origin !== origin) {
      throw new Error('L’API CloudVPN doit utiliser une origine HTTPS.');
    }
    this.#origin = url.origin;
    this.#savedSession = savedSession;
  }

  get hasSession() {
    return this.#session !== null;
  }

  async #request(path, {method = 'GET', body, timeout = 15000, headers = {}} = {}) {
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    const url = this.#origin + '/api' + path;
    const options = {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(timeout)
    };
    const response = await (this.#network ?? globalThis).fetch(url, options);
    if (!response.ok) {
      const type = response.headers.get('content-type') || '';
      const message = type.startsWith('text/plain') ? (await response.text()).trim() : '';
      const error = new Error(response.status === 401 && path !== '/login'
        ? 'Ta connexion a expiré.'
        : message || `L’API CloudVPN a répondu HTTP ${response.status}.`);
      error.status = response.status;
      throw error;
    }
    return response;
  }

  async login(email, password) {
    if (typeof email !== 'string' || typeof password !== 'string' || email.length > 254 || password.length > 256) {
      throw new Error('Identifiants invalides.');
    }
    const response = await this.#request('/login', {
      method: 'POST', body: {email, password}, headers: {'X-CloudVPN-Client': 'desktop'}
    });
    return this.#accept(response);
  }

  async #accept(response, previous = null) {
    const cookie = response.headers.getSetCookie().map(value => value.split(';', 1)[0])
      .find(value => sessionCookie.test(value));
    if (!cookie) throw new Error('L’API n’a pas émis de session CloudVPN.');
    const refresh = response.headers.get('X-CloudVPN-Refresh');
    if ((previous || refresh !== null) && !refreshToken.test(refresh)) {
      throw new Error('Jeton de renouvellement invalide.');
    }
    const account = await response.json();
    if (previous && this.#session !== previous) throw new Error('Session remplacée.');
    const session = Object.assign(previous ?? {}, {cookie, refresh});
    this.#session = session;
    let rememberError = '';
    try {
      if (!previous) this.#savedSession?.clear();
      await this.#savedSession?.save(this.#origin, session, () => this.#session === session);
    } catch (error) {
      console.error('Impossible de mettre à jour la session enregistrée.', error);
      rememberError = 'Impossible de mémoriser la session sur cet appareil.';
    }
    return {account, rememberError};
  }

  async #renew(session) {
    const response = await this.#request('/refresh', {
      method: 'POST', headers: {Authorization: 'Bearer ' + session.refresh}
    });
    await this.#accept(response, session);
  }

  async #authenticated(path, timeout, body, method = body ? 'POST' : 'GET') {
    const session = this.#session;
    if (!session) throw Object.assign(new Error('Ta connexion a expiré.'), {status: 401});
    const request = cookie => this.#request(path, {timeout, method, body, headers: {Cookie: cookie}});
    const cookie = session.cookie;
    try {
      try {
        return await request(cookie);
      } catch (error) {
        if (error.status !== 401 || !session.refresh || this.#session !== session) throw error;
      }
      // A late 401 may belong to a cookie that another request already rotated.
      if (session.cookie === cookie) {
        this.#renewing ??= this.#renew(session).finally(() => { this.#renewing = null; });
        await this.#renewing;
      }
      if (this.#session !== session) throw new Error('Session remplacée.');
      return await request(session.cookie);
    } catch (error) {
      if (error.status === 401 && this.#session === session) {
        this.#session = null;
        this.#savedSession?.clear();
      }
      throw error;
    }
  }

  async me(timeout) {
    if (!this.#session) return null;
    return (await this.#authenticated('/me', timeout)).json();
  }

  async restore() {
    if (!this.#session) {
      const saved = await this.#savedSession?.load(this.#origin);
      // Older versions sealed only the access cookie.
      const session = typeof saved === 'string' ? {cookie: saved} : saved;
      if (!sessionCookie.test(session?.cookie)) return null;
      if (session.refresh != null && !refreshToken.test(session.refresh)) return null;
      this.#session = session;
    }
    try {
      return await this.me(5000);
    } catch (error) {
      if (error.status === 401) return null;
      throw error;
    }
  }

  async usage(device) {
    return (await this.#authenticated('/me/usage?except=' + device, 6000)).json();
  }

  async sendUsage(device, buckets) {
    await this.#authenticated('/me/usage', 5000, {device, buckets});
  }

  async sessions() {
    return (await this.#authenticated('/sessions?shared=1')).json();
  }

  async join(name) {
    if (!sessionName.test(name)) throw new Error('Session CloudVPN invalide.');
    await this.#authenticated('/sessions/' + name + '/join', 15000, {});
  }

  async release({name, shared}) {
    if (!sessionName.test(name) || !Number.isInteger(shared.my_slot)) return;
    await this.#authenticated('/sessions/' + name + '/peers/' + shared.my_slot, 5000, {ref: shared.my_ref}, 'DELETE');
  }

  async profile(name, decodeQR) {
    if (typeof name !== 'string' || !sessionName.test(name)) {
      throw new Error('Session CloudVPN invalide.');
    }
    const base = '/sessions/' + encodeURIComponent(name);
    let response;
    try {
      response = await this.#authenticated(base + '/config');
    } catch (error) {
      // Both routes enforce the same sessionProfile authorization on the server.
      if (!decodeQR || error.status !== 404) throw error;
      try {
        const qr = await this.#authenticated(base + '/qr');
        if (qr.headers.get('content-type') !== 'image/png') throw new Error('QR CloudVPN invalide.');
        return await decodeQR(Buffer.from(await qr.arrayBuffer()));
      } catch (fallback) {
        if (fallback.status === 401) throw fallback;
        throw new Error('Profil indisponible (configuration HTTP 404, QR ' +
          (fallback.status ? 'HTTP ' + fallback.status : 'illisible') + '). Actualise les profils ou vérifie ton accès.');
      }
    }
    if (response.headers.get('content-type')?.split(';')[0] !== 'application/octet-stream') {
      throw new Error('Profil WireGuard invalide.');
    }
    return response.text();
  }

  async logout() {
    // Revoke the latest pair even if rotation was already in flight.
    await this.#renewing?.catch(() => {});
    const session = this.#session;
    this.#session = null;
    this.#savedSession?.clear();
    if (!session) return;
    try {
      if (session.refresh) {
        await this.#request('/desktop/logout', {
          method: 'POST', headers: {Authorization: 'Bearer ' + session.refresh}
        });
      } else {
        await this.#request('/logout', {method: 'POST', headers: {Cookie: session.cookie}});
      }
    } catch (error) {
      if (error.status !== 401) console.error('Impossible de révoquer la session côté serveur.', error);
    }
  }
}
