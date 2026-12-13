import test from 'node:test';
import assert from 'node:assert/strict';
import {calendar, aggregate} from './usage.js';
import {allowedView} from './state.js';

test('statistics navigation and local calendar boundaries', () => {
  for (const admin of [true,false]) assert.equal(allowedView('statistics',admin),'statistics');
  const date = new Date(2024,2,31,10);
  const feb = calendar('month',-1,date);
  assert.equal(feb.labels.length,29);
  assert.equal(feb.until,+new Date(2024,2,1));
  assert.equal(calendar('year',-1,date).from,+new Date(2023,0,1));
  assert.equal(calendar('day',0,date).until,+new Date(2024,3,1));
});

test('legacy traffic remains in the totals and is never attributed by guesswork', () => {
  const range = calendar('day',0,new Date(2026,1,1));
  const {totals,points} = aggregate([
    {hour:range.from,received:100,sent:50,linode:150},
    {hour:range.from+3600000,received:5,sent:4},
    {hour:range.until,received:200,sent:3}
  ],range);
  assert.equal(totals.bytes,159);
  assert.equal(totals.unknown,9);
  assert.equal(points[0].received,100);
});
