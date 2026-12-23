enum Kind { A = 1, B = 2 }
interface A { readonly kind: Kind.A; readonly f: string }
interface B { readonly kind: Kind.B; readonly n: number }
function makeB(): B { return { kind: Kind.B, n: 4660 }; }
function pick<T extends { readonly kind: Kind }>(from: T, which: number): Extract<A | B, Pick<T, "kind">>;
function pick(from: { readonly kind: Kind }, which: number): A | B {
    return which === 0 ? { kind: Kind.A, f: "hello" } : makeB();
}
const asked: { readonly kind: Kind.A | Kind.B } = { kind: Kind.A };
const got = pick(asked, 1);
console.log(String((got as A | B).kind));
