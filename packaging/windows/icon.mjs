// 仕様: docs/spec/windows-distribution.md#実現内容what
// Preserve the original PNG artwork from the macOS icon in a multi-size ICO.
import { readFileSync, writeFileSync } from 'node:fs';
const source = readFileSync(new URL('../../myicon.icns', import.meta.url));
const images = new Map();
for (let offset = 8; offset < source.length;) {
  const length = source.readUInt32BE(offset + 4);
  if (length < 8 || offset + length > source.length) throw new Error('Invalid ICNS chunk');
  const data = source.subarray(offset + 8, offset + length);
  if (data.subarray(0, 8).equals(Buffer.from('89504e470d0a1a0a', 'hex'))) {
    const size = data.readUInt32BE(16);
    if (size === data.readUInt32BE(20) && [32, 64, 128, 256].includes(size)) images.set(size, data);
  }
  offset += length;
}
if (images.size !== 4) throw new Error('Missing required icon sizes');
const entries = [...images.entries()].sort(([a], [b]) => a - b);
const header = Buffer.alloc(6 + entries.length * 16);
header.writeUInt16LE(1, 2);
header.writeUInt16LE(entries.length, 4);
let offset = header.length;
entries.forEach(([size, data], index) => {
  const pos = 6 + index * 16;
  header[pos] = header[pos + 1] = size === 256 ? 0 : size;
  header.writeUInt16LE(1, pos + 4);
  header.writeUInt16LE(32, pos + 6);
  header.writeUInt32LE(data.length, pos + 8);
  header.writeUInt32LE(offset, pos + 12);
  offset += data.length;
});
writeFileSync(new URL('./OmniShot.ico', import.meta.url), Buffer.concat([header, ...entries.map(([, data]) => data)]));
