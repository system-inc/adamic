function read<T extends { readonly v: string | number }>(from: T): string {
    return String(from.v);
}
const held: readonly { readonly v: number }[] = [{ v: 4660 }, { v: 2 }];
console.log(held.map((one) => read(one)).join(' '));
console.log(held.map(read).join(' '));
