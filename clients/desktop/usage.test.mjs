import {test} from 'node:test';
import assert from 'node:assert/strict';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {Usage} from './usage.mjs';
import {summarize} from './src/statistics.mjs';

function directory(t) {
  const folder = mkdtempSync(join(tmpdir(), 'cvpn-usage-'));
  t.after(() => rmSync(folder, {recursive: true, force: true}));
  return folder;
}

test('hour rollover, sleep and reconnection do not duplicate traffic or time', t => {
  const usage = new Usage(directory(t), 'test', {id: 1}, {}, true);
  const boundary = Math.floor(Date.now()/3600000)*3600000;
  usage.last = boundary - 2000;
  usage.sample({received: 20, sent: 4}, true, boundary - 1000);
  usage.sample({received: 60, sent: 14}, false, boundary + 1000);
  usage.sample(null, false, boundary + 3000);
  usage.sample(null, false, boundary + 300000);
  usage.sample({received: 12, sent: 1}, true, boundary + 301000);
  const [a,b] = Object.values(usage.local.hours);
  assert.deepEqual([a.received, a.sent, a.protected, a.observed], [40,9,1000,2000]);
  assert.deepEqual([b.received, b.sent, b.protected, b.observed], [32,6,1000,4000]);
});

test('queued readings persist per user, retry after restart and exclude this installation', async t => {
  const dir = directory(t);
  const sent = [];
  const api = {
    sendUsage: async (id, rows) => {sent.push({id,rows}); if (sent.length === 1) throw new Error('offline');},
    usage: async id => {assert.equal(id, sent[0].id); return [{received: 99}];}
  };
  const create = id => new Usage(dir, 'test', {id}, api, true);
  const usage = create(1);
  usage.sample({received: 125, sent: 2}, true);
  await usage.sync();
  const next = create(1);
  await next.sync();
  await next.sync();
  assert.equal(sent.length, 2);
  assert.deepEqual(sent[0],sent[1]);
  assert.deepEqual((await next.snapshot()).rows.map(r => r.received), [99,125]);
  assert.deepEqual(create(2).local.hours, {});
});

test('day, leap month and year use the same local calendar and aggregate devices', () => {
  const now = new Date(2024, 1, 29, 13);
  const rows = [now,now,new Date(2024,1,1),new Date(2024,0,1),new Date(2023,11,30)]
    .map(d => ({hour: +d, received: 10, sent: 1, protected: 500, observed: 1000}));
  for (const [period,count,received] of [['day',24,20],['month',29,30],['year',12,40]]) {
    const {points,total} = summarize(rows, period, 0, now);
    assert.equal(points.length,count);
    assert.equal(total.received,received);
    assert.equal(total.protected/total.observed,0.5);
  }
  assert.equal(summarize(rows,'year',-1,now).total.received,10);
});

test('attributes only new byte deltas when switching provider within an hour', async t => {
  let batch;
  const usage = new Usage(directory(t), 'test', {id: 1}, {
    sendUsage: async (_, rows) => {batch = rows;}
  }, true);
  const start = Math.floor(Date.now()/3600000)*3600000;
  usage.last = start;
  usage.sample({received: 100, sent: 50}, true, start + 1000, 'linode');
  usage.sample({received: 150, sent: 75}, false, start + 2000, 'linode');
  usage.sample({received: 10, sent: 5}, true, start + 3000, 'vultr');
  await usage.sync();
  assert.equal(batch.length, 1);
  assert.equal(batch[0].linode, 225);
  assert.equal(batch[0].vultr, 15);
  assert.equal(batch[0].received + batch[0].sent, 240);
});
