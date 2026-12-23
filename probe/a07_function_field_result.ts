function read<T extends { readonly get: () => string | number }>(from: T): string {
    return String(from.get());
}
const held: { readonly get: () => number } = { get: () => 4660 };
console.log(read<{ readonly get: () => number }>(held));
