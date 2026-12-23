function loose<T extends object>(from: T): { readonly [P in keyof T]: T[P] | undefined } {
    return from;
}
const seen: { readonly v: number | undefined; readonly w: boolean | undefined } = loose<{ readonly v: number; readonly w: boolean }>({ v: 4660, w: true });
console.log(`${String(seen.v ?? 7)} ${String(seen.w ?? false)}`);
