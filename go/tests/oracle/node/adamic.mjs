// adamic.mjs: the Adamic runtime for the Node oracle: panic, and the files and arguments 0.2 opens.
//
// A panic writes one line to stderr and exits 70 without running catch or finally. Blocking stdio
// makes preceding writes reach their descriptors before process.exit, including pipes on macOS.
export { encodeJson } from './json_encode.mjs';
export { decodeJson } from './json_decode.mjs';

import { lstatSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';

// A second failure while the first is being reported (stderr closed under it, say) ends the program
// at once. Without this, the write fails, that failure is another uncaught exception, whose report
// fails the same way, forever, at full speed: two orphaned processes once ran for half an hour so.
let panicking = false;

// Explicit exit stops source execution at once, but the host event loop must remain alive
// until both streams have written everything already queued. Only generated code calls
// this helper: raw source Node keeps its own process.exit behavior for the oracle.
const exitSignal = Symbol('Adamic exit');
let exiting = false;

export function processExiting() {
    return exiting;
}

export function processExit(code) {
    // Validate before committing to exit, so an invalid code remains catchable.
    process.exitCode = code;
    const status = process.exitCode ?? 0;
    exiting = true;
    const drained = [process.stdout, process.stderr].map(
        (stream) => new Promise((resolve) => stream.write('', resolve)),
    );
    Promise.all(drained).then(() => process.exit(status));
    throw exitSignal;
}

process.on('uncaughtException', (error) => {
    if(error === exitSignal) {
        return;
    }
    if(panicking) {
        process.exit(70);
    }
    panicking = true;
    let message = String(error);
    // Preserve the independently observed function from V8's stack. Generated
    // backend function labels carry the same source name after their index.
    if(message === 'RangeError: Maximum call stack size exceeded') {
        const frame = String(error.stack).split('\n')[1] ?? '';
        const name = frame.match(/^\s*at ([^ ()]+) \(/)?.[1];
        if(name) message += ` in ${name.replace(/^function_\d+_/, '')}`;
    }
    process.stderr.write(`adamic: panic: ${message}\n`);
    process.exit(70);
});

for(const stream of [process.stdout, process.stderr]) {
    // Node exposes this on pipe and terminal handles; regular files already write synchronously.
    stream._handle?.setBlocking(true);
    // An explicit exit owns its status; still let the other stream drain.
    stream.on('error', () => {
        if(!exiting) process.exit(70);
    });
}

export function panic(message) {
    process.stderr.write(`adamic: panic: ${message}\n`);
    process.exit(70);
}

// firstLinkTrap ends a first-link program where it reached a unit lowering couldn't lower, as the native
// runtime's adamic_first_link_trap does: one line to stderr, and exit 75, which is never a pass.
export function firstLinkTrap(message) {
    process.stderr.write(`adamic: first-link trap: ${message}\n`);
    process.exit(75);
}

// isPanic is what the JavaScript backend's catch and finally ask of a value they caught, since a panic
// is never the program's to catch. Here a panic exits the process where it stands (panic above, and the
// uncaught handler), so no panic is ever a value a catch holds: false, for every value. The Workers
// runtime, whose panic throws, answers by the value's identity (go/internal/worker/runtime.mjs).
export function isPanic() {
    return false;
}

// readTextFile reads a file as Node's readFileSync(path, 'utf8') decodes it: invalid bytes become
// U+FFFD by the WHATWG decoder's rules, and a byte-order mark stays, as U+FEFF. A failure is a value,
// since there are no exceptions to throw yet, and its message is Adamic's own words, the same on
// every platform, where Node's own wording isn't. The native runtime says the same (input.c).
export function readTextFile(path) {
    try {
        return { outcome: 'Success', text: readFileSync(path, 'utf8') };
    }
    catch(error) {
        return { outcome: 'Failure', message: `cannot read ${path}: ${failure(error.code, false)}` };
    }
}

// readBinaryFile reads a file as Node's readFileSync(path) does, and hands its bytes over as a plain
// Uint8Array, not a Buffer: a Buffer's slice shares memory where a Uint8Array's copies, so a Buffer
// would let a program tell this backend from the native one by a method it can call. The array is
// built by copying, so it owns an exact ArrayBuffer of its own where readFileSync's Buffer, for a
// small file, is a view into Node's shared pool. A failure is readTextFile's, in the same words, and
// a file past Node's 2 GiB limit throws `ERR_FS_FILE_TOO_LARGE`, a code `failure` doesn't name, so
// its reason is 'failed' (input.c).
export function readBinaryFile(path) {
    try {
        const buffer = readFileSync(path);
        return { outcome: 'Success', bytes: new Uint8Array(buffer) };
    }
    catch(error) {
        return { outcome: 'Failure', message: `cannot read ${path}: ${failure(error.code, false)}` };
    }
}

// writeTextFile writes a file as Node's writeFileSync(path, text) does: made if it isn't there,
// emptied if it is, the text as UTF-8 with a lone surrogate written as U+FFFD.
export function writeTextFile(path, text) {
    try {
        writeFileSync(path, text);
        return { outcome: 'Success' };
    }
    catch(error) {
        return { outcome: 'Failure', message: `cannot write ${path}: ${failure(error.code, true)}` };
    }
}

// failure is the reason in Adamic's words. When a write can't find its path, what's missing is a
// directory, not the file.
function failure(code, writing) {
    switch(code) {
        case 'ENOENT':
        case 'ENOTDIR':
            return writing ? 'no such directory' : 'no such file';
        case 'EACCES':
        case 'EPERM':
            return 'permission denied';
        case 'EISDIR':
            return 'is a directory';
    }
    return 'failed';
}

// utf8ByteLength and utf8At are a string's UTF-8 as TextEncoder writes it, a lone surrogate as U+FFFD's
// three bytes. The last string asked about is kept encoded, since a loop asks about one string byte
// after byte. utf8At panics, in the native runtime's words (utf8.c), where the index isn't a byte.
let utf8Text = '';
let utf8Encoded = Buffer.alloc(0);

export function utf8ByteLength(text) {
    return Buffer.byteLength(text, 'utf8');
}

export function utf8At(text, index) {
    if(text !== utf8Text) {
        utf8Text = text;
        utf8Encoded = Buffer.from(text, 'utf8');
    }
    if(!(index >= 0 && index < utf8Encoded.length && index === Math.trunc(index))) {
        panic(`RangeError: utf8At index ${index} is not a byte of a text of ${utf8Encoded.length} bytes`);
    }
    return utf8Encoded[index];
}

// readDirectory is a directory's names as readdirSync gives them: libuv's scandir, sorted by their
// bytes, without . and .., each decoded as UTF-8. The native runtime sorts and decodes the same way
// (directory.c).
export function readDirectory(path) {
    try {
        return { outcome: 'Success', names: readdirSync(path) };
    }
    catch(error) {
        return { outcome: 'Failure', message: `cannot read directory ${path}: ${listingFailure(error.code)}` };
    }
}

function listingFailure(code) {
    switch(code) {
        case 'ENOENT':
            return 'no such directory';
        case 'ENOTDIR':
            return 'not a directory';
        case 'EACCES':
        case 'EPERM':
            return 'permission denied';
    }
    return 'failed';
}

// fileStatus is what a path names, as statSync sees it, following a symbolic link, with whether the
// path is itself one, as lstatSync sees it. A link to nothing is no such file, as statSync says.
export function fileStatus(path) {
    try {
        const link = lstatSync(path);
        const status = link.isSymbolicLink() ? statSync(path) : link;
        const type = status.isFile() ? 'file' : status.isDirectory() ? 'directory' : 'other';
        return { outcome: 'Success', type, size: status.size, symbolicLink: link.isSymbolicLink() };
    }
    catch(error) {
        return { outcome: 'Failure', message: `cannot read status of ${path}: ${failure(error.code, false)}` };
    }
}

// programArguments is the arguments after the program, as process.argv.slice(2) is when Node runs the
// program itself (node.mjs takes its own place out of argv first). A new array every call.
export function programArguments() {
    return process.argv.slice(2);
}

// The sequential witness: only item and index, in input order, stopping at the first throw.
export function parallelMap(items, work) {
    return items.map((item, index) => work(item, index));
}

// adamic:file-system/File's object, for a program's own source. The JavaScript backend's output imports the
// functions by name, and a program imports File.
export const File = Object.freeze({ readText: readTextFile, readBytes: readBinaryFile, write: writeTextFile });
