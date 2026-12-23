function loose<T extends object>(from: T): { readonly [P in keyof T]: T[P] | null | undefined } {
    return from;
}
const held: { v: number; tall: boolean } = { v: 4660, tall: true };
const seen: { readonly v: number | null | undefined; readonly tall: boolean | null | undefined } = loose<{ v: number; tall: boolean }>(held);
held.v = 3;
console.log(`${String(seen.v ?? 7)} ${String(seen.tall ?? false)}`);
