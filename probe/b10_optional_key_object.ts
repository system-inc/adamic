type O = { readonly n: number };
const record: Record<string, O | null> = { a: null, b: { n: 1 } };
function read(from: Record<string, O | null> | null | undefined, key: string): string { const got = from?.[key]; return got === null ? 'null' : got === undefined ? 'undefined' : String(got.n); }
console.log([read(record, 'a'), read(record, 'b'), read(record, 'c'), read(null, 'a')].join());
