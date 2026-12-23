function loose<T extends object>(from: T): { readonly [P in keyof T]: T[P] | undefined } {
    return from;
}
const seen: { readonly v: string | undefined } = loose<{ readonly v: string }>({ v: 'hello' });
console.log((seen.v ?? 'none').slice(1));
