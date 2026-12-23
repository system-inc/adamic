function read<T extends { readonly v: string | number }, S extends T>(from: S): string {
    return String(from.v);
}
console.log(read<{ readonly v: string | number }, { readonly v: number }>({ v: 1 }));
