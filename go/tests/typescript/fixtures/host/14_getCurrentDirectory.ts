// From TypeScript 6.0.3, src/compiler/core.ts:1891; adapted line 1891; stage3 83a79ca5aec1f805037a0746927d8267c507b095
// Adaptations: 48-memoize (A applied)
// From TypeScript 6.0.3, src/compiler/sys.ts:1501; adapted line 1502
// Adaptations: none
// Census reason: TS2591

import * as _fs from 'node:fs';
import * as _path from 'node:path';
import { tmpdir } from 'node:os';
import process from 'node:process';
const scratch = _fs.mkdtempSync(_path.join(tmpdir(), 'adamic-host-'));
export function memoize<T>(callback: (() => T) | undefined): () => T {
    let value: T;
    return () => {
        if(callback) {
            value = callback();
            callback = undefined;
        }
        return value;
    };
}
const getCurrentDirectory = memoize(() => process.cwd());

try {
    const previous = process.cwd();
    try {
        process.chdir(scratch);
        console.log(String(getCurrentDirectory() === scratch));
        _fs.mkdirSync(_path.join(scratch, 'child'));
        process.chdir(_path.join(scratch, 'child'));
        console.log(String(getCurrentDirectory() === scratch));
    }
    finally {
        process.chdir(previous);
    }
}
finally {
    _fs.rmSync(scratch, { recursive: true, force: true });
}
