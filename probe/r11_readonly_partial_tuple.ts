function part<T extends object>(from: T): { readonly [P in keyof T]?: T[P] } {
    return from;
}
const held: readonly number[] = [4660, 2];
const seen: readonly (number | undefined)[] = part<readonly number[]>(held);
console.log(String(seen[0] ?? 7));
