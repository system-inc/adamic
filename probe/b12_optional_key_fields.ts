type T = { readonly a: number[] | null; readonly b: number[] | null };
function read(from: T | undefined, key: 'a' | 'b'): string { const got = from?.[key]; return got === null ? 'null' : got === undefined ? 'undefined' : 'list'; }
console.log([read({ a: null, b: [1] }, 'a'), read({ a: null, b: [1] }, 'b'), read(undefined, 'a')].join());
