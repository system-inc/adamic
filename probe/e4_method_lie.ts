enum Kind { A = 1, B = 2 }
interface A { readonly kind: Kind.A; readonly f: string }
interface B { readonly kind: Kind.B; readonly n: number }
function makeB(): B { return { kind: Kind.B, n: 4660 }; }
class Picker {
    pick<T extends { readonly kind: Kind }>(from: T, which: number): Extract<A | B, Pick<T, "kind">>;
    pick(from: { readonly kind: Kind }, which: number): A | B {
        return which === 0 ? { kind: Kind.A, f: "hello" } : makeB();
    }
}
const asked: { readonly kind: Kind.A } = { kind: Kind.A };
console.log(new Picker().pick(asked, 1).f.slice(1));
