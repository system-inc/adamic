function loose<T extends object>(from: T): { readonly [P in keyof T]: T[P] | undefined } {
    return from;
}
const held: number[] = [1, 2];
const seen: readonly (number | undefined)[] = loose<number[]>(held);
console.log(String((seen[0] ?? 7) + (seen[1] ?? 7)));
