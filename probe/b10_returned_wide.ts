function widen<U extends string | number>(from: { readonly v: U }): { readonly v: string | number } {
    return from;
}
const count: { readonly v: number } = { v: 4660 };
console.log(String(widen<number>(count).v));
