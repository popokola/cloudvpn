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
  const draft = {provider: 'hetzner', location: 'hel1', hours: '3', mode: 'mobile'};
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {getItem: key => key === 'cloudvpn:draft:member' ? JSON.stringify(draft) : null}
  });
  t.after(() => descriptor ? Object.defineProperty(globalThis, 'localStorage', descriptor) : delete globalThis.localStorage);
  assert.deepEqual(readDraft('member'), draft);
  assert.deepEqual(readDraft('other'), {provider: 'vultr', location: '', hours: '2', mode: null});
});

test('le thème système suit les préférences et les modes fixes ont la priorité', () => {
  assert.equal(resolveTheme('system', true), 'dark');
  assert.equal(resolveTheme('system', false), 'light');
  assert.equal(resolveTheme('light', true), 'light');
  assert.equal(resolveTheme('dark', false), 'dark');
});
