function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
console.log(read<{ readonly v: string | number }>({ v: 1 }));
console.log(read<{ readonly v: string | number }>({ v: 'hello' }));
