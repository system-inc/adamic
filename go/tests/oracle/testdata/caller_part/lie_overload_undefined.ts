function make<T extends { readonly v: string | number }>(from: T, held: true): { readonly v: T['v'] };
function make<T extends { readonly v: string | number }>(from: T, held: false): undefined;
function make(
    from: { readonly v: string | number },
    held: boolean,
): { readonly v: string | number } | undefined {
    return held ? { v: 4660 } : undefined;
}
console.log(make<{ readonly v: string }>({ v: 'hello' }, true).v.slice(1));
