function read<T extends { readonly v: string | number }>(from: T): string {
    return typeof from.v === 'string' ? from.v.slice(1) : 'number';
}
console.log(read<{ readonly v: number }>({ v: 1 }));
