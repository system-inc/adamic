enum Kind { A = 1, B = 2 }
interface A { readonly type: Kind.A; readonly f: string }
interface B { readonly type: Kind.B; readonly n: number }
function makeB(): B { return { type: Kind.B, n: 4660 }; }
function pick<T extends { readonly type: Kind }>(from: T, which: number): Extract<A | B, Pick<T, "type">>;
function pick(from: { readonly type: Kind }, which: number): A | B {
    return which === 0 ? { type: Kind.A, f: "hello" } : makeB();
}
const asked: { readonly type: Kind.A } = { type: Kind.A };
console.log(pick(asked, 1).f.slice(1));
