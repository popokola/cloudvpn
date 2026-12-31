import test from 'node:test';
import assert from 'node:assert/strict';
import {PassThrough} from 'node:stream';
import {EventEmitter, once} from 'node:events';
import {WindowsNetwork} from './windows-network.mjs';
import {CloudVPNAPI} from './api.mjs';
import {windowsTunnel} from './windows-tunnel.mjs';

const configuration = `[Interface]
PrivateKey = Z${'A'.repeat(42)}=
Address = 10.77.0.2/32, fd77::2/128
DNS = 1.1.1.1

[Peer]
PublicKey = ${'B'.repeat(42)}A=
Endpoint = 192.0.2.1:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25
`;

function fixture(changeRoute) {
  const relay = Object.assign(new EventEmitter(), {stdin: new PassThrough(), stdout: new PassThrough()});
  const api = {
    sessions: async () => ['a', 'b'].map(name => ({
      name, ip: '192.0.2.1', destination: name.toUpperCase(), expires: new Date(Date.now() + 60000).toISOString(), profile: true
    })),
    profile: async () => configuration
  };
  let launches = 0;
  const vpn = windowsTunnel(api, () => { launches++; return relay; }, changeRoute);
  return {api, vpn, relay, launches: () => launches, reply: status => relay.stdout.write(JSON.stringify({status}) + '\n')};
}

test('switches on one relay and waits for handshake and stop confirmation', async () => {
  const {vpn, relay, reply, launches} = fixture();
  for (const name of ['a', 'b']) {
    const data = once(relay.stdin, 'data');
    const connecting = vpn.connect(name);
    assert.equal(JSON.parse((await data)[0]).configuration, configuration);
    reply('connecting');
    assert.equal(vpn.status().status, 'connecting');
    await assert.rejects(vpn.connect('b'), /déjà/);
    reply('connected');
    assert.deepEqual(await connecting, {name, status: 'connected', destination: name.toUpperCase()});
  }
  assert.equal(launches(), 1);
  const stopping = vpn.disconnect();
  assert.equal(vpn.status().status, 'disconnecting');
  reply('disconnected');
  assert.equal((await stopping).status, 'disconnected');
});

test('joins an attached public VPN and releases its slot after disconnect', async () => {
  const {vpn, relay, api, reply} = fixture();
  const session = {name: 'cvpn-test', attached: true, port: 51821, shared: {public: true, ready: true},
    ip: '192.0.2.1', destination: 'Paris', expires: '9999-01-01T00:00:00Z'};
  api.sessions = async () => [session];
  api.join = async name => {
    assert.equal(name, session.name);
    session.shared.my_slot = 1;
    session.profile = 'public.conf';
  };
  let released;
  api.release = async profile => { released = profile.name; };
  api.profile = async () => configuration.replace('10.77.', '10.78.').replace('fd77', 'fd78').replace(':51820', ':51821');
  const data = once(relay.stdin, 'data');
  const connecting = vpn.connect(session.name);
  assert.equal(JSON.parse((await data)[0]).configuration, await api.profile());
  reply('connected');
  await connecting;
  const stopping = vpn.disconnect();
  reply('disconnected');
  await stopping;
  assert.equal(released, session.name);
});

test('rejects unknown profiles and cancels in-flight fetch at logout', async () => {
  const {vpn, launches} = fixture();
  await assert.rejects(vpn.connect('c'), /indisponible/);
  const connecting = vpn.connect('a');
  await vpn.disconnect();
  await assert.rejects(connecting, /annulée/);
  assert.equal(launches(), 0);
});

test('failed relay never reports success', async () => {
  const {vpn, relay} = fixture();
  const connecting = vpn.connect('a');
  await once(relay.stdin, 'data');
  relay.emit('close');
  await assert.rejects(connecting, /inaccessible/);
  assert.equal(vpn.status().status, 'unknown');
});

test('never starts WireGuard with an empty, mismatched or unavailable profile', async () => {
  const {vpn, api, launches} = fixture();
  for (const body of ['', '404 page not found', configuration.replace('192.0.2.1', '192.0.2.2'), configuration + 'PostUp = x']) {
    api.profile = async () => body;
    await assert.rejects(vpn.connect('a'), /profil reçu/);
  }
  api.profile = async () => { throw new Error('HTTP 404'); };
  await assert.rejects(vpn.connect('a'), /404/);
  assert.equal(launches(), 0);
});

test('restores a rotated session and authenticates both profile routes', async t => {
  let saved;
  const vault = {
    save: (_, session) => { saved = structuredClone(session); },
    load: () => structuredClone(saved),
    clear: () => { saved = null; }
  };
  const pair = key => Response.json({email: 'tester@example.org'}, {headers: {
    'Set-Cookie': '__Host-cloudvpn=' + key + '; Secure',
    'X-CloudVPN-Refresh': key.repeat(64)
  }});
  let refreshes = 0;
  let qrStatus = 200;
  t.mock.method(globalThis, 'fetch', async (url, {headers}) => {
    const path = new URL(url).pathname;
    if (path === '/api/login') return pair('a');
    if (path === '/api/refresh') {
      assert.equal(headers.Authorization, 'Bearer ' + 'a'.repeat(64));
      refreshes++;
      return pair('b');
    }
    if (path === '/api/desktop/logout') {
      assert.equal(headers.Authorization, 'Bearer ' + 'b'.repeat(64));
      return new Response(null, {status: 204});
    }
    if (headers.Cookie === '__Host-cloudvpn=a') return new Response('', {status: 401});
    assert.equal(headers.Cookie, '__Host-cloudvpn=b');
    if (path === '/api/me') return Response.json({email: 'tester@example.org'});
    if (path === '/api/sessions/cvpn-test/config') return new Response('', {status: 404});
    assert.equal(path, '/api/sessions/cvpn-test/qr');
    return new Response('png', {status: qrStatus, headers: {'Content-Type': 'image/png'}});
  });
  const create = () => new CloudVPNAPI('https://example.org', vault, new WindowsNetwork());
  await create().login('tester@example.org', 'fake');
  assert.equal((await create().restore()).email, 'tester@example.org');
  const api = create();
  await api.restore();
  assert.equal(refreshes, 1);
  assert.equal(await api.profile('cvpn-test', png => png.toString() === 'png' && configuration), configuration);
  qrStatus = 404;
  await assert.rejects(api.profile('cvpn-test', () => configuration), /QR HTTP 404/);
  await api.logout();
  assert.equal(saved, null);
});

test('ignores a stale poll, pauses during handshake and changes routes on switch and stop', async () => {
  const routes = [];
  const {vpn, relay, reply, api} = fixture(active => routes.push(active));
  const sessions = api.sessions;
  let rejectOld;
  api.sessions = () => new Promise((_, reject) => { rejectOld = reject; });
  const old = vpn.pollProfiles();
  api.sessions = sessions;
  for (const name of ['a', 'b']) {
    const written = once(relay.stdin, 'data');
    const connect = vpn.connect(name);
    assert.deepEqual(await vpn.pollProfiles(), {changing: true});
    await written;
    assert.deepEqual(await vpn.pollProfiles(), {changing: true});
    reply('connected');
    await connect;
  }
  rejectOld(new Error('fetch failed'));
  assert.deepEqual(await old, {changing: true});
  assert.equal((await vpn.pollProfiles()).profiles.length, 2);
  const stop = vpn.disconnect();
  reply('disconnected');
  await stop;
  assert.deepEqual(routes, [true, true, false]);
});

test('retries a reset GET on the new network and never repeats a refresh POST', async t => {
  const network = new WindowsNetwork();
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (_, {dispatcher, method}) => {
    calls.push(dispatcher);
    if (method === 'POST' || calls.length === 2) {
      throw new TypeError('fetch failed', {cause: {code: 'ECONNRESET'}});
    }
    return Response.json([]);
  });
  const options = {method: 'GET', signal: AbortSignal.timeout(3000)};
  const url = 'https://example.org/api/sessions';
  await network.fetch(url, options);
  network.changeRoute(true);
  assert.deepEqual(await (await network.fetch(url, options)).json(), []);
  assert.notEqual(calls[0], calls[1]);
  await assert.rejects(network.fetch(url, {...options, method: 'POST'}), /via le VPN.*ECONNRESET/);
  assert.equal(calls.length, 4);
});

test('waits for the entire download and validation before opening the relay', async () => {
  const {vpn, relay, api, reply, launches} = fixture();
  const download = Promise.withResolvers();
  api.profile = () => download.promise;
  const connect = vpn.connect('a');
  assert.equal(vpn.status().status, 'checking');
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(vpn.status().status, 'downloading');
  assert.equal(launches(), 0);
  await assert.rejects(vpn.connect('a'), /déjà/);
  const written = once(relay.stdin, 'data');
  download.resolve(configuration);
  await written;
  assert.equal(launches(), 1);
  reply('connecting');
  assert.equal(vpn.status().waiting, true);
  reply('connected');
  await connect;
  api.profile = async () => configuration.replace('ZAAA', 'AAAA');
  await assert.rejects(vpn.connect('b'), /clé WireGuard/);
  assert.equal(vpn.status().name, 'a');
  assert.equal(relay.stdin.readableLength, 0);
  vpn.dispose();
});
