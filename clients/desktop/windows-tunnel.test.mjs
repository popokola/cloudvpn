import test from 'node:test';
import assert from 'node:assert/strict';
import {PassThrough} from 'node:stream';
import {EventEmitter, once} from 'node:events';
import {windowsTunnel} from './windows-tunnel.mjs';

function fixture() {
  const relay = Object.assign(new EventEmitter(), {stdin: new PassThrough(), stdout: new PassThrough()});
  const api = {
    sessions: async () => ['a', 'b'].map(name => ({
      name, destination: name.toUpperCase(), expires: new Date(Date.now() + 60000).toISOString(), profile: true
    })),
    profile: async name => 'secret-' + name
  };
  let launches = 0;
  const vpn = windowsTunnel(api, () => { launches++; return relay; });
  return {api, vpn, relay, launches: () => launches, reply: status => relay.stdout.write(JSON.stringify({status}) + '\n')};
}

test('switches on one relay and waits for handshake and stop confirmation', async () => {
  const {vpn, relay, reply, launches} = fixture();
  for (const name of ['a', 'b']) {
    const data = once(relay.stdin, 'data');
    const connecting = vpn.connect(name);
    assert.equal(JSON.parse((await data)[0]).configuration, 'secret-' + name);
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
