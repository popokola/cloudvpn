// Run twice with the same isolated user-data directory on a Windows runner.
const {app, BrowserWindow, Menu} = require('electron');
const {join} = require('node:path');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {setTimeout: delay} = require('node:timers/promises');

const origin = 'https://cloudvpn.example';
process.env.CLOUDVPN_API_ORIGIN = origin;
const save = process.argv.includes('--save-test-session');
const account = {email: 'tester@example.org'};
const session = {cookie: '__Host-cloudvpn=abc', refresh: 'a'.repeat(64)};
let renewed = false;
globalThis.fetch = async (url, {headers}) => {
  assert.equal(new URL(url).origin, origin);
  switch (new URL(url).pathname) {
    case '/api/me':
      if (headers.Cookie === session.cookie) return new Response('', {status: 401});
      assert.equal(headers.Cookie, '__Host-cloudvpn=def');
      return Response.json(account);
    case '/api/refresh':
      assert.equal(headers.Authorization, 'Bearer ' + session.refresh);
      renewed = true;
      return Response.json(account, {headers: {
        'Set-Cookie': '__Host-cloudvpn=def; Secure', 'X-CloudVPN-Refresh': 'b'.repeat(64)
      }});
    case '/api/sessions':
      return Response.json([]);
    default:
      throw new Error('Unexpected request');
  }
};

async function run() {
  const {rememberedSession} = await import('../desktop/local-state.mjs');
  await app.whenReady();
  if (save) {
    await rememberedSession.save(origin, session, () => true);
    assert.ok(!readFileSync(join(app.getPath('userData'), 'sealed-session')).includes(session.refresh));
    return;
  }
  const {checkedProfile, decodeProfileQR} = await import('../desktop/windows-profile.mjs');
  const profile = await decodeProfileQR(readFileSync(join(__dirname, 'test-profile.png')));
  checkedProfile(profile, '192.0.2.1');
  await import('../desktop/main.mjs');
  for (let i = 0; i < 80; i++) {
    await delay(200);
    const win = BrowserWindow.getAllWindows().find(w => w.isVisible() && w.isFocusable());
    if (!win || !renewed || win.getOpacity() < 1) continue;
    if (!(await win.webContents.executeJavaScript("!!document.querySelector('.workspace .connection-status')"))) continue;
    assert.equal(Menu.getApplicationMenu(), null);
    assert.equal((await rememberedSession.load(origin)).refresh, 'b'.repeat(64));
    rememberedSession.clear();
    assert.equal(await rememberedSession.load(origin), null);
    return;
  }
  throw new Error('Dashboard did not open after session renewal');
}
run().then(() => app.exit(0), err => {console.error(err); app.exit(1);});
