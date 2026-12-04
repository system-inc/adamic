/*
 * crypto/sha1 and crypto/sha256's sums, for the port of cohere's internal/gitignore/tracked_index.go, whose
 * verifyIndexChecksum holds an index to the checksum git writes after it. 'adamic' has no digest, so the
 * two are written here from the Secure Hash Standard. A word is a number held to 32 bits: a sum is cut
 * back with `>>> 0`, as Go's uint32 wraps, and the bitwise operators read a word as ToInt32 does, whose
 * bits are the same.
 */

import { panic } from 'adamic';

// The first 32 bits of the fractional parts of the cube roots of the first 64 primes: SHA-256's round
// constants.
const sha256Constants = [
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5, 0xd807aa98,
    0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786,
    0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8,
    0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
    0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819,
    0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a,
    0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
    0xc67178f2,
];

// wordAt is the word at index of a list of words.
function wordAt(words: readonly number[], index: number): number {
    return words[index] ?? panic('sha: a word past the end of its list');
}

// byteAt is the byte at index of a message.
function byteAt(bytes: Uint8Array, index: number): number {
    return bytes[index] ?? panic('sha: a byte past the end of its message');
}

// readWord is the big-endian word at offset of a message.
function readWord(bytes: Uint8Array, offset: number): number {
    return (
        ((byteAt(bytes, offset) << 24) |
            (byteAt(bytes, offset + 1) << 16) |
            (byteAt(bytes, offset + 2) << 8) |
            byteAt(bytes, offset + 3)) >>>
        0
    );
}

// rotateLeft is bits.RotateLeft32 for a count from 1 to 31.
function rotateLeft(word: number, count: number): number {
    return ((word << count) | (word >>> (32 - count))) >>> 0;
}

// rotateRight is a word rotated count bits to the right, for a count from 1 to 31.
function rotateRight(word: number, count: number): number {
    return rotateLeft(word, 32 - count);
}

/*
 * finalBlocks is the end of a message of length bytes as both sums read it: the bytes after its last
 * whole 64-byte block, the 0x80 byte that closes it, zeros, and its length in bits as a big-endian 64-bit
 * number, in one block or, when the length has no room left in the first, two.
 */
function finalBlocks(bytes: Uint8Array, length: number): Uint8Array {
    const whole = length - (length % 64);
    const remaining = length - whole;
    const blocks = new Uint8Array(remaining < 56 ? 64 : 128);
    for(let index = 0; index < remaining; index++) {
        blocks[index] = byteAt(bytes, whole + index);
    }
    blocks[remaining] = 0x80;
    // The length in bits: its high word, length * 8 / 2^32, and its low word, length * 8 cut to 32 bits.
    const high = Math.floor(length / 0x20000000);
    const low = (length * 8) >>> 0;
    const end = blocks.length;
    for(let shift = 0; shift < 4; shift++) {
        blocks[end - 8 + shift] = (high >>> (24 - shift * 8)) & 0xff;
        blocks[end - 4 + shift] = (low >>> (24 - shift * 8)) & 0xff;
    }
    return blocks;
}

// digestOf is a sum's words as its bytes, big-endian.
function digestOf(state: readonly number[]): Uint8Array {
    const digest = new Uint8Array(state.length * 4);
    for(let index = 0; index < state.length; index++) {
        const word = wordAt(state, index);
        for(let shift = 0; shift < 4; shift++) {
            digest[index * 4 + shift] = (word >>> (24 - shift * 8)) & 0xff;
        }
    }
    return digest;
}

// sha1Block folds the 64-byte block at offset of bytes into state, with schedule as room for its 80 words.
function sha1Block(state: number[], schedule: number[], bytes: Uint8Array, offset: number): void {
    for(let round = 0; round < 16; round++) {
        schedule[round] = readWord(bytes, offset + round * 4);
    }
    for(let round = 16; round < 80; round++) {
        schedule[round] = rotateLeft(
            wordAt(schedule, round - 3) ^
                wordAt(schedule, round - 8) ^
                wordAt(schedule, round - 14) ^
                wordAt(schedule, round - 16),
            1,
        );
    }
    let a = wordAt(state, 0);
    let b = wordAt(state, 1);
    let c = wordAt(state, 2);
    let d = wordAt(state, 3);
    let e = wordAt(state, 4);
    for(let round = 0; round < 80; round++) {
        let mixed = 0;
        let constant = 0;
        if(round < 20) {
            mixed = (b & c) | (~b & d);
            constant = 0x5a827999;
        }
        else if(round < 40) {
            mixed = b ^ c ^ d;
            constant = 0x6ed9eba1;
        }
        else if(round < 60) {
            mixed = (b & c) | (b & d) | (c & d);
            constant = 0x8f1bbcdc;
        }
        else {
            mixed = b ^ c ^ d;
            constant = 0xca62c1d6;
        }
        const next = (rotateLeft(a, 5) + (mixed >>> 0) + e + constant + wordAt(schedule, round)) >>> 0;
        e = d;
        d = c;
        c = rotateLeft(b, 30);
        b = a;
        a = next;
    }
    state[0] = (wordAt(state, 0) + a) >>> 0;
    state[1] = (wordAt(state, 1) + b) >>> 0;
    state[2] = (wordAt(state, 2) + c) >>> 0;
    state[3] = (wordAt(state, 3) + d) >>> 0;
    state[4] = (wordAt(state, 4) + e) >>> 0;
}

// sha1.Sum of the first length bytes of bytes.
export function sha1Sum(bytes: Uint8Array, length: number): Uint8Array {
    const state = [0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0];
    const schedule = Array.from({ length: 80 }, () => 0);
    const whole = length - (length % 64);
    for(let offset = 0; offset < whole; offset += 64) {
        sha1Block(state, schedule, bytes, offset);
    }
    const final = finalBlocks(bytes, length);
    for(let offset = 0; offset < final.length; offset += 64) {
        sha1Block(state, schedule, final, offset);
    }
    return digestOf(state);
}

// sha256Block folds the 64-byte block at offset of bytes into state, with schedule as room for its 64
// words.
function sha256Block(state: number[], schedule: number[], bytes: Uint8Array, offset: number): void {
    for(let round = 0; round < 16; round++) {
        schedule[round] = readWord(bytes, offset + round * 4);
    }
    for(let round = 16; round < 64; round++) {
        const early = wordAt(schedule, round - 15);
        const late = wordAt(schedule, round - 2);
        const small0 = rotateRight(early, 7) ^ rotateRight(early, 18) ^ (early >>> 3);
        const small1 = rotateRight(late, 17) ^ rotateRight(late, 19) ^ (late >>> 10);
        schedule[round] =
            (wordAt(schedule, round - 16) + (small0 >>> 0) + wordAt(schedule, round - 7) + (small1 >>> 0)) >>> 0;
    }
    let a = wordAt(state, 0);
    let b = wordAt(state, 1);
    let c = wordAt(state, 2);
    let d = wordAt(state, 3);
    let e = wordAt(state, 4);
    let f = wordAt(state, 5);
    let g = wordAt(state, 6);
    let h = wordAt(state, 7);
    for(let round = 0; round < 64; round++) {
        const large1 = rotateRight(e, 6) ^ rotateRight(e, 11) ^ rotateRight(e, 25);
        const choice = (e & f) ^ (~e & g);
        const first =
            (h + (large1 >>> 0) + (choice >>> 0) + wordAt(sha256Constants, round) + wordAt(schedule, round)) >>> 0;
        const large0 = rotateRight(a, 2) ^ rotateRight(a, 13) ^ rotateRight(a, 22);
        const majority = (a & b) ^ (a & c) ^ (b & c);
        const second = ((large0 >>> 0) + (majority >>> 0)) >>> 0;
        h = g;
        g = f;
        f = e;
        e = (d + first) >>> 0;
        d = c;
        c = b;
        b = a;
        a = (first + second) >>> 0;
    }
    state[0] = (wordAt(state, 0) + a) >>> 0;
    state[1] = (wordAt(state, 1) + b) >>> 0;
    state[2] = (wordAt(state, 2) + c) >>> 0;
    state[3] = (wordAt(state, 3) + d) >>> 0;
    state[4] = (wordAt(state, 4) + e) >>> 0;
    state[5] = (wordAt(state, 5) + f) >>> 0;
    state[6] = (wordAt(state, 6) + g) >>> 0;
    state[7] = (wordAt(state, 7) + h) >>> 0;
}

// sha256.Sum256 of the first length bytes of bytes.
export function sha256Sum(bytes: Uint8Array, length: number): Uint8Array {
    const state = [0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19];
    const schedule = Array.from({ length: 64 }, () => 0);
    const whole = length - (length % 64);
    for(let offset = 0; offset < whole; offset += 64) {
        sha256Block(state, schedule, bytes, offset);
    }
    const final = finalBlocks(bytes, length);
    for(let offset = 0; offset < final.length; offset += 64) {
        sha256Block(state, schedule, final, offset);
    }
    return digestOf(state);
}
