interface Maker {
    <T extends { readonly v: string | number }>(from: T): T['v'];
}
function fixed(from: { readonly v: string | number }): string | number {
    return 4660;
}
const make: Maker = fixed;
console.log(make<{ readonly v: string }>({ v: 'hello' }).slice(1));
