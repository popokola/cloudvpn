import {isIPv4} from 'node:net';
import jsQR from 'jsqr';

export async function decodeProfileQR(png) {
  // Bound dimensions before passing the authenticated PNG to Electron.
  if (png.length < 24 || png.length > 512 * 1024 || png.readUInt32BE(0) !== 0x89504e47 ||
      png.readUInt32BE(16) > 1536 || png.readUInt32BE(20) !== png.readUInt32BE(16)) {
    throw new Error('Image de profil invalide.');
  }
  const {nativeImage} = await import('electron');
  const image = nativeImage.createFromBuffer(png);
  const {width, height} = image.getSize();
  if (image.isEmpty() || width !== png.readUInt32BE(16) || width !== height) throw new Error('QR illisible.');
  // The backend returns a monochrome QR, so BGRA and RGBA are equivalent.
  return jsQR(new Uint8ClampedArray(image.toBitmap()), width, height)?.data;
}

export function checkedProfile(text, serverIP) {
  const clean = typeof text === 'string' ? text.replaceAll('\r\n', '\n').trim() : '';
  const key = '[A-Za-z0-9+/]{43}=';
  const pattern = new RegExp(
    '^\\[Interface\\]\\nPrivateKey = ' + key +
    '\\nAddress = 10\\.77\\.0\\.([0-9]{1,3})/32, fd77::\\1/128\\nDNS = 1\\.1\\.1\\.1\\n\\n' +
    '\\[Peer\\]\\nPublicKey = ' + key +
    '\\nEndpoint = ([0-9.]+):51820\\nAllowedIPs = 0\\.0\\.0\\.0/0, ::/0\\nPersistentKeepalive = 25$'
  );
  const match = pattern.exec(clean);
  if (!match || !isIPv4(serverIP) || match[2] !== serverIP || Number(match[1]) < 2 || Number(match[1]) > 254) {
    throw new Error('Le profil reçu est incomplet ou ne correspond pas au VPS sélectionné.');
  }
  for (const [, value] of clean.matchAll(/^(?:Private|Public)Key = (.+)$/gm)) {
    const bytes = Buffer.from(value, 'base64');
    if (bytes.length !== 32 || bytes.toString('base64') !== value || bytes.every(byte => byte === 0)) {
      throw new Error('Le profil reçu contient une clé WireGuard invalide.');
    }
  }
  return clean + '\n';
}
