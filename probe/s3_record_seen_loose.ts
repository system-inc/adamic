function loose<T extends object>(from: T): { readonly [P in keyof T]: T[P] | undefined } {
    return from;
}
const held: Record<string, number> = { a: 1, b: 4660 };
const seen: { readonly [key: string]: number | undefined } = loose<Record<string, number>>(held);
const key = ['', 'b'].join('');
console.log(String(seen[key] ?? 7));
