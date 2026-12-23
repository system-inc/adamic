interface Maker {
    readonly make: {
        <T extends { readonly v: string | number }>(from: T): T['v'];
        (from: { readonly v: string | number }, times: number): string | number;
    };
}
function fixed(from: { readonly v: string | number }, times?: number): number {
    return times ?? 4660;
}
const maker: Maker = { make: fixed };
console.log(maker.make<{ readonly v: string }>({ v: 'hello' }).slice(1));
