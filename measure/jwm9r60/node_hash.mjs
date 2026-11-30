// #jwm9r60's measure kit, never lands: fill_bytes.a's bytes built in Node, then Node's own createHash.
//
//	node node_hash.mjs fill <byte count>   prints what fill.a prints
//	node node_hash.mjs hash <byte count>   prints what hash.a prints
import { createHash } from 'node:crypto';

const [mode, text] = process.argv.slice(2);
const length = Number.parseInt(text ?? '', 10);
if ((mode !== 'fill' && mode !== 'hash') || !Number.isInteger(length) || length < 0) {
	process.stderr.write('usage: node node_hash.mjs fill|hash <byte count>\n');
	process.exit(2);
}

const bytes = new Uint8Array(length);
let state = 2463534242 | 0;
for (let index = 0; index < length; index++) {
	state ^= state << 13;
	state ^= state >>> 17;
	state ^= state << 5;
	bytes[index] = state & 255;
}
let sum = 0;
for (let index = 0; index < length; index++) {
	sum = (sum * 31 + bytes[index]) | 0;
}
const checksum = sum >>> 0;
if (mode === 'fill') {
	console.log(`${length} ${checksum}`);
} else {
	console.log(`${length} ${checksum} ${createHash('sha256').update(bytes).digest('hex')}`);
}
