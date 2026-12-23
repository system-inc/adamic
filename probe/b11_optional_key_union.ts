type V = string | number[] | null;
const record: Record<string, V> = { a: null, b: [1], c: 'x' };
function read(from: Record<string, V> | undefined, key: string): string { const got = from?.[key]; return got === null ? 'null' : got === undefined ? 'undefined' : typeof got; }
console.log([read(record, 'a'), read(record, 'b'), read(record, 'c'), read(record, 'd'), read(undefined, 'a')].join());
