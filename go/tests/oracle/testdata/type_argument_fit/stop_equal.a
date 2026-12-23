function read<T extends { readonly v: string | number }>(from: T): string {
    return from.v === 1 ? 'one' : 'other';
}
console.log(read<{ readonly v: number }>({ v: 1 }));
