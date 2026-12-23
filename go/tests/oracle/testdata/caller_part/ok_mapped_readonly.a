function view<T extends { readonly v: string }>(from: T): { readonly [P in keyof T]?: T[P] } {
    return from;
}
console.log((view<{ readonly v: string }>({ v: 'hello' }).v ?? 'none').slice(1));
