/*
 * copy: a 200,000-element array of small objects copied element by element as new objects, fifty
 * times, each copy checksummed and let go (#cgn2cwt). Today's regions hold no array (an array's
 * elements grow by realloc, documentation/memory.md), so each copy is a balanced tree of the new objects in
 * the array's order, made fresh, and the statement that checksums it is a region (array_copy.ts is
 * the copy into a fresh array, for its count line).
 */
import * as NodeFileSystem from 'node:fs';
import * as NodeProcess from 'node:process';
import * as NodeTimers from 'node:timers';

interface ItemInterface {
    readonly x: number;
    readonly y: number;
}

interface CopyInterface {
    readonly x: number;
    readonly y: number;
    readonly left: CopyInterface | undefined;
    readonly right: CopyInterface | undefined;
}

const empty: ItemInterface = { x: 0, y: 0 };

// copyRange copies count elements from start: the first here, then the rest halved between two subtrees.
function copyRange(source: readonly ItemInterface[], start: number, count: number): CopyInterface {
    const item = source[start] ?? empty;
    if(count === 1) {
        return { x: item.x, y: item.y, left: undefined, right: undefined };
    }
    if(count === 2) {
        return { x: item.x, y: item.y, left: copyRange(source, start + 1, 1), right: undefined };
    }
    const half = Math.floor((count - 1) / 2);
    return {
        x: item.x,
        y: item.y,
        left: copyRange(source, start + 1, half),
        right: copyRange(source, start + 1 + half, count - 1 - half),
    };
}

function checksum(copy: CopyInterface): number {
    let total = copy.x * 3 + copy.y;
    if(copy.left !== undefined) {
        total += checksum(copy.left);
    }
    if(copy.right !== undefined) {
        total += checksum(copy.right);
    }
    return total;
}

function copyAll(source: readonly ItemInterface[]): number {
    const total = checksum(copyRange(source, 0, source.length));
    return total;
}

function resident(): string {
    for(const line of NodeFileSystem.readFileSync('/proc/self/status', 'utf8').split('\n')) {
        if(line.startsWith('VmRSS:')) {
            return line.slice(6).trim();
        }
    }
    return 'unknown';
}

const source: ItemInterface[] = [];
for(let index = 0; index < 200000; index += 1) {
    source.push({ x: index % 1000, y: (index * 7) % 13 });
}
let total = 0;
for(let round = 0; round < 50; round += 1) {
    total += copyAll(source);
}
console.log(`copy checksum ${total}`);
console.error(`vmrss last ${resident()}`);
// The resident set after an idle wait, only when asked (ADAMIC_BENCH_QUIET=1): bench never sets it,
// so a timed run never includes the 400 ms sleep, which it did on both native's and Node's wall
// (#dqfvqff, J-h66sxf2). A read of what a thread keeps idle sets it.
function printQuietResident(): void {
    console.error(`vmrss quiet ${resident()}`);
}
if(NodeProcess.env.ADAMIC_BENCH_QUIET === '1') {
    NodeTimers.setTimeout(printQuietResident, 400);
}
