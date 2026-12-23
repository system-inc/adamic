const record: Record<string, string> = { a: 'x' };
function read(from: Record<string, string> | undefined, key: string): string { const got = from?.[key]; return got === undefined ? 'undefined' : got; }
console.log([read(record, 'a'), read(undefined, 'a')].join());
