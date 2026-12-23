function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
function hand<T extends { readonly v: string | number }>(from: T): string {
    return read(from);
}
console.log(hand<{ readonly v: number }>({ v: 1 }));
