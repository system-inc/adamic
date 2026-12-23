function read<T extends { readonly v: string | number }>(from: readonly T[]): string {
    return from.map((one) => String(one.v)).join();
}
console.log(read<{ readonly v: number }>([{ v: 1 }, { v: 2 }]));
