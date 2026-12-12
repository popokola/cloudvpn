// Wrap the existing square PNG in an ICO directory for Electron and Inno Setup.
import {readFileSync, writeFileSync} from 'node:fs';
const png = readFileSync(new URL('../../frontend/public/cloudvpn-icon.png', import.meta.url));
if (process.argv.includes('--verify')) {
  const app = readFileSync(new URL('../desktop/release/CloudVPN-win32-x64/CloudVPN.exe', import.meta.url));
  if (!app.includes(png)) throw new Error('Missing CloudVPN icon in packaged executable');
  process.exit(0);
}
const size = png.readUInt32BE(16);
if (size !== png.readUInt32BE(20) || size > 256) throw new Error('Invalid icon size');
const header = Buffer.alloc(22);
header.writeUInt16LE(1, 2);
header.writeUInt16LE(1, 4);
header[6] = header[7] = size % 256;
header.writeUInt16LE(1, 10);
header.writeUInt16LE(32, 12);
header.writeUInt32LE(png.length, 14);
header.writeUInt32LE(header.length, 18);
writeFileSync(new URL('../desktop/release/CloudVPN.ico', import.meta.url), Buffer.concat([header, png]));
