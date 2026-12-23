function read<T extends { readonly make: () => string | number }>(from: T): string {
    return String(from.make());
}
const one: { readonly make: () => number } = { make: () => 1 };
console.log(read(one));
