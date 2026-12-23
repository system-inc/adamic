const record: Record<string, number[] | null> = { a: null, b: [1] };
function read(from: Record<string, number[] | null> | undefined, key: string): string { const got = from?.[key]; return got === null ? 'null' : got === undefined ? 'undefined' : 'list'; }
console.log([read(record, 'a'), read(record, 'b'), read(record, 'c'), read(undefined, 'a')].join());
