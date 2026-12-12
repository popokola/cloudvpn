import assert from 'node:assert/strict';
import test from 'node:test';
import {allowedView, readDraft, readView, resolveTheme} from './state.js';

test('la vue reste sélectionnée après lecture de l’URL et respecte le rôle', t => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'location');
  Object.defineProperty(globalThis, 'location', {configurable: true, value: {hash: '#sessions'}});
  t.after(() => descriptor ? Object.defineProperty(globalThis, 'location', descriptor) : delete globalThis.location);
  assert.equal(allowedView(readView(), false), 'sessions');
  assert.equal(allowedView('history', true), 'history');
  assert.equal(allowedView('history', false), 'create');
});

test('la destination et la durée sont restaurées pour le bon compte', t => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const drafts = {
    'cloudvpn:draft:member': {provider: 'hetzner', location: 'hel1', hours: '3', mode: 'mobile'},
    'cloudvpn:draft:linode': {provider: 'linode', location: 'fr-par', hours: '1', mode: 'mobile'}
  };
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {getItem: key => drafts[key] ? JSON.stringify(drafts[key]) : null}
  });
  t.after(() => descriptor ? Object.defineProperty(globalThis, 'localStorage', descriptor) : delete globalThis.localStorage);
  assert.deepEqual(readDraft('member'), drafts['cloudvpn:draft:member']);
  assert.deepEqual(readDraft('linode'), drafts['cloudvpn:draft:linode']);
  assert.deepEqual(readDraft('other'), {provider: 'vultr', location: '', hours: '2', mode: null});
});

test('le thème système suit les préférences et les modes fixes ont la priorité', () => {
  assert.equal(resolveTheme('system', true), 'dark');
  assert.equal(resolveTheme('system', false), 'light');
  assert.equal(resolveTheme('light', true), 'light');
  assert.equal(resolveTheme('dark', false), 'dark');
});

test('deux onglets et plusieurs requêtes partagent une seule rotation', async t => {
  const first = await import('./state.js?first');
  const second = await import('./state.js?second');
  let fresh = false;
  let rotations = 0;
  let writes = 0;
  let queue = Promise.resolve();
  const original = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
  Object.defineProperty(globalThis, 'navigator', {configurable: true, value: {
    locks: {request: (key, fn) => {
      assert.equal(key, 'cloudvpn-session');
      queue = queue.then(fn);
      return queue;
    }}
  }});
  t.after(() => original ? Object.defineProperty(globalThis, 'navigator', original) : delete globalThis.navigator);
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.equal(options.credentials, 'include');
    if (url === '/api/web/refresh') {
      assert.equal(options.method, 'POST');
      rotations++;
      fresh = true;
    }
    if (!fresh) return new Response('', {status: 401, headers: {'X-CloudVPN-Renew': '1'}});
    if (options.method === 'PATCH') {
      assert.equal(options.body, '{"theme":"light"}');
      writes++;
    }
    return Response.json({id: 'member'});
  });
  const result = await Promise.all([first.api('/me'), second.api('/sessions'), first.api('/me/preferences', {
    method: 'PATCH', body: {theme: 'light'}
  })]);
  assert.equal(rotations, 1);
  assert.equal(writes, 1);
  assert.ok(result.every(item => item.id === 'member'));
});

test('pas de renouvellement sur identifiants refusés ou visite anonyme', async t => {
  const {api} = await import('./state.js');
  const requests = [];
  t.mock.method(globalThis, 'fetch', async url => {
    requests.push(url);
    return new Response('Connexion requise.', {status: 401});
  });
  await assert.rejects(api('/login', {method: 'POST'}), {status: 401});
  await assert.rejects(api('/me'), {status: 401});
  assert.deepEqual(requests, ['/api/login?client=web', '/api/me']);
});

test('une panne de renouvellement reste réessayable', async t => {
  const {api} = await import('./state.js');
  t.mock.method(globalThis, 'fetch', async url => url === '/api/web/refresh'
    ? new Response('Indisponible', {status: 503})
    : new Response('', {status: 401, headers: {'X-CloudVPN-Renew': '1'}}));
  await assert.rejects(api('/me'), {status: 503});
});
