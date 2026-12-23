function make<T extends { readonly v: string | number }>(from: T, held: true): { readonly v: T['v'] };
function make<T extends { readonly v: string | number }>(from: T, held: false): undefined;
function make<T extends { readonly v: string | number }>(from: T, held: boolean): { readonly v: T['v'] } | undefined {
    return held ? { v: from.v } : undefined;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, true).v.slice(1));
