interface Maker {
    readonly make: {
        (from: { readonly v: string | number }, times: number): string | number;
        <T extends { readonly v: string | number }>(from: T): T['v'];
    };
}
function fixed(from: { readonly v: string | number }, times?: number): number {
    return times ?? 4660;
}
const maker: Maker = { make: fixed };
console.log(maker.make<{ readonly v: string }>({ v: 'hello' }).slice(1));
