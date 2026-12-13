// Run twice with the same isolated user-data directory on a Windows runner.
const {app, BrowserWindow, Menu, screen} = require('electron');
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
let resetsLeft = 0;
let recovered = false;
globalThis.fetch = async (url, {headers}) => {
  if (url === 'https://github.com/popokola/cloudvpn/releases/download/v99.0.0/CloudVPN-Setup-x64.exe') {
    return new Response('test');
  }
  assert.equal(new URL(url).origin, origin);
  console.log('Mock API', new URL(url).pathname);
  switch (new URL(url).pathname) {
    case '/api/updates':
      return Response.json({version: '99.0.0', platform: 'windows', arch: 'x64', preview: false, sha256: require('node:crypto').createHash('sha256').update('test').digest('hex')});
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
    case '/api/me/usage':
      return Response.json([{hour: Date.now(), received: 1500000, sent: 500000, observed: 3600000, protected: 2700000}]);
    case '/api/sessions':
      if (resetsLeft > 0) {
        resetsLeft--;
        throw new TypeError('fetch failed', {cause: {code: 'ECONNRESET'}});
      }
      return Response.json([{name: 'cvpn-test', destination: 'Paris', profile: 'test.conf', ip: '192.0.2.1',
        expires: new Date(Date.now() + 60000).toISOString()}]);
    case '/api/sessions/cvpn-test/config':
      await delay(800);
      recovered = true;
      // End before the privileged relay. This runner has no live VPN account.
      return new Response('Profil de test indisponible.', {status: 409, headers: {'Content-Type': 'text/plain'}});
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
    assert.deepEqual(await rememberedSession.load(origin), session);
    return;
  }
  assert.deepEqual(await rememberedSession.load(origin), session);
  const {checkedProfile, decodeProfileQR} = await import('../desktop/windows-profile.mjs');
  const profile = await decodeProfileQR(readFileSync(join(__dirname, 'test-profile.png')));
  checkedProfile(profile, '192.0.2.1');
  await import('../desktop/main.mjs');
  for (let i = 0; i < 80; i++) {
    await delay(200);
    const win = BrowserWindow.getAllWindows().find(w => w.isVisible() && w.isFocusable());
    if (i === 12 || i === 65) {
      console.log('UI state', {renewed, visible: !!win, opacity: win?.getOpacity(),
        text: await win?.webContents.executeJavaScript('document.body.innerText.slice(0,250)')});
    }
    if (!win || !renewed || win.getOpacity() < 1 || win.getMinimumSize()[0] === 1) continue;
    if (!(await win.webContents.executeJavaScript("!!document.querySelector('.workspace .connection-status')"))) continue;
    if (!(await win.webContents.executeJavaScript("!!document.querySelector('.vpn input')"))) continue;
    assert.equal(Menu.getApplicationMenu(), null);
    const {workArea} = screen.getDisplayMatching(win.getBounds());
    assert.deepEqual(win.getMinimumSize(), [Math.min(962, workArea.width), Math.min(723, workArea.height)]);
    await win.webContents.executeJavaScript("document.querySelector('.update-hint').click()");
    await delay(300);
    assert.ok(await win.webContents.executeJavaScript("document.querySelector('.updates').innerText.includes('99.0.0')"));
    await win.webContents.executeJavaScript("document.querySelector('.updates button').click()");
    for (let j = 0; j < 50; j++) {
      if (await win.webContents.executeJavaScript("document.querySelector('.updates').innerText.includes('prête à installer')")) break;
      await delay(100);
    }
    assert.ok(await win.webContents.executeJavaScript("document.querySelector('.updates').innerText.includes('prête à installer')"));
    await win.webContents.executeJavaScript("document.querySelectorAll('nav button')[1].click()");
    await delay(500);
    assert.equal(await win.webContents.executeJavaScript("document.querySelector('.transfer-row strong').textContent"), '2 Mo');
    assert.equal(await win.webContents.executeJavaScript("document.querySelectorAll('[role=tab]').length"), 3);
    await win.webContents.executeJavaScript("document.querySelector('nav button').click()");
    await delay(200);
    resetsLeft = 4;
    await win.webContents.executeJavaScript("document.querySelector('.vpn input').click()");
    await delay(100);
    await win.webContents.executeJavaScript("document.querySelector('.vpn-actions button.primary').click()");
    let downloading = false;
    for (let j = 0; j < 100 && !recovered; j++) {
      await delay(100);
      downloading ||= await win.webContents.executeJavaScript("document.querySelector('.connection-status h2').innerText.includes('Téléchargement')");
    }
    assert.ok(downloading, 'Missing download progress');
    assert.ok(recovered, 'Profile request did not recover after the network reset');
    assert.ok(await win.webContents.executeJavaScript("!!document.querySelector('.vpn input:checked')"));
    assert.equal((await rememberedSession.load(origin)).refresh, 'b'.repeat(64));
    rememberedSession.clear();
    assert.equal(await rememberedSession.load(origin), null);
    return;
  }
  throw new Error('Dashboard did not open after session renewal');
}
run().then(() => app.quit(), err => {console.error(err); app.exit(1);});
