function read<T extends { readonly v?: number }>(from: T): string {
    return String((from.v ?? 7) + 1);
}
console.log(read<{ readonly v: number }>({ v: 4660 }));
