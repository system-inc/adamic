function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: string | number }>({ v: 'hello' }));
console.log(read<{ readonly v: number }>({ v: 1 }));
