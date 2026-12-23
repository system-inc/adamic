interface A {
    readonly kind: 'a';
    readonly v: string | number;
}
interface B {
    readonly kind: 'b';
    readonly v: string | number;
}
function read<T extends A | B>(from: T): string {
    return String(from.v);
}
const one: { readonly kind: 'a'; readonly v: number } = { kind: 'a', v: 1 };
console.log(read(one));
