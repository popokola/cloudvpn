import {spawn} from 'node:child_process';
import {join} from 'node:path';
import {createInterface} from 'node:readline';
import assert from 'node:assert/strict';

const executable = join(process.env.ProgramFiles, 'CloudVPN', 'resources', 'vpn', 'CloudVPNService.exe');
const relay = spawn(executable, ['client'], {timeout: 15000});
const lines = createInterface({input: relay.stdout})[Symbol.asyncIterator]();
async function request(action, expected) {
  relay.stdin.write(JSON.stringify({action, configuration: 'invalid', expires: Date.now() + 30000}) + '\n');
  const line = await lines.next();
  assert.equal(line.done, false, 'Service closed the pipe');
  assert.equal(JSON.parse(line.value).status, expected);
}
try {
  await request('connect', 'error');
  await request('disconnect', 'disconnected');
} finally {
  relay.stdin.end();
}
