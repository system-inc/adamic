enum Kind { A = 1, B = 2 }
interface A { readonly kind: Kind.A; readonly f: string }
interface B { readonly kind: Kind.B; readonly n: number }
function makeB(): B { return { kind: Kind.B, n: 4660 }; }
function pick<T extends { readonly kind: Kind; readonly v: string | number }>(from: T, use: (part: T["v"]) => void): Extract<A | B, Pick<T, "kind">>;
function pick(from: { readonly kind: Kind; readonly v: string | number }, use: (part: string | number) => void): A | B {
    use(4660);
    return { kind: Kind.A, f: "hello" };
}
const asked: { readonly kind: Kind.A; readonly v: string } = { kind: Kind.A, v: "hi" };
console.log(pick(asked, (part) => { console.log(part.slice(1)); }).f);
