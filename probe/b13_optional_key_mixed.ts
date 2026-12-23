type T = { readonly a: number[] | null; readonly b: string };
function read(from: T | undefined, key: 'a' | 'b'): string { const got = from?.[key]; return got === null ? 'null' : got === undefined ? 'undefined' : typeof got; }
console.log([read({ a: null, b: 'x' }, 'a'), read({ a: null, b: 'x' }, 'b'), read(undefined, 'a')].join());
