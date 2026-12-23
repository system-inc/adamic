function hand<T extends { readonly v: string | number }>(
    from: T,
    read: (one: { readonly v: string | number }) => string,
): string {
    return read(from);
}
console.log(hand<{ readonly v: number }>({ v: 1 }, (one) => String(one.v)));
