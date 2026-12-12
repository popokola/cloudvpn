import {Agent} from 'undici';
import {setTimeout as delay} from 'node:timers/promises';

const retryDelays = [350, 800, 1500, 3000];
const retryable = new Set([
  'ECONNRESET', 'ECONNABORTED', 'ETIMEDOUT', 'EPIPE', 'ENETDOWN', 'EHOSTUNREACH',
  'ENETUNREACH', 'EADDRNOTAVAIL', 'EAI_AGAIN', 'ENOTFOUND', 'UND_ERR_SOCKET',
  'UND_ERR_CONNECT_TIMEOUT', 'UND_ERR_HEADERS_TIMEOUT', 'UND_ERR_BODY_TIMEOUT'
]);

function networkCode(error) {
  if (error.name === 'TimeoutError') return 'ETIMEDOUT';
  return error.cause?.code || error.cause?.errors?.[0]?.code;
}

function describe(error, tunneled) {
  const code = networkCode(error);
  const reason = ['ENOTFOUND', 'EAI_AGAIN'].includes(code) ? 'Résolution DNS impossible'
    : ['ETIMEDOUT', 'UND_ERR_CONNECT_TIMEOUT'].includes(code) ? 'Délai de connexion dépassé'
    : /CERT|TLS|SSL/.test(code) ? 'Erreur de certificat ou de connexion TLS'
    : 'Connexion à l’API interrompue';
  const detail = /^[A-Z0-9_]{2,64}$/.test(code) ? ' (' + code + ')' : '';
  return new Error(reason + (tunneled ? ' via le VPN' : '') + detail + '.', {cause: error});
}

export class WindowsNetwork {
  #agent = new Agent();
  #tunneled = false;

  changeRoute(tunneled) {
    // The VPS forwards IPv4 only. Keep the IPv6 default route inside WireGuard.
    const previous = this.#agent;
    this.#tunneled = tunneled;
    this.#agent = new Agent(tunneled ? {connect: {family: 4, autoSelectFamily: false}} : {});
    void previous.close().catch(() => {});
  }

  async fetch(url, options) {
    const agent = this.#agent;
    const tunneled = this.#tunneled;
    for (let attempt = 0; ; attempt++) {
      try {
        const response = await fetch(url, {...options, dispatcher: agent});
        // Consume the body here so a socket lost mid-response is also retried.
        const body = response.body ? await response.arrayBuffer() : null;
        return new Response(body, {status: response.status, headers: response.headers});
      } catch (error) {
        // Login and refresh can rotate credentials. Never replay a POST.
        if (options.method !== 'GET' || !retryable.has(networkCode(error)) ||
            attempt >= retryDelays.length || options.signal.aborted || agent !== this.#agent) {
          throw describe(error, tunneled);
        }
        try {
          await delay(retryDelays[attempt], undefined, {signal: options.signal});
        } catch {
          throw describe(options.signal.reason, tunneled);
        }
        if (agent !== this.#agent) throw describe(error, tunneled);
      }
    }
  }
}
