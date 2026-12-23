function part<T extends object>(from: T): { readonly [P in keyof T]?: T[P] } {
    return from;
}
const held: { v: number; name: string } = { v: 4660, name: 'hello' };
const seen: { readonly v?: number; readonly name?: string } = part<{ v: number; name: string }>(held);
console.log(`${String(seen.v ?? 7)} ${(seen.name ?? 'none').slice(1)}`);
