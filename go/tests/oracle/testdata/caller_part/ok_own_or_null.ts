function make<T extends { readonly v?: { readonly a: number } | string }>(from: T): T['v'] | null {
    return from.v ?? null;
}
const none = make<{ readonly v?: { readonly a: number } }>({});
const one = make<{ readonly v?: { readonly a: number } }>({ v: { a: 3 } });
console.log((none === null ? 'null' : 'there') + (one ? String(one.a) : 'none'));
