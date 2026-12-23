interface A { readonly kind: "a"; readonly f: { readonly text: string } }
interface B { readonly kind: "b"; readonly f: { readonly count: number } }
function makeA(): A { return { kind: "a", f: { text: "hello" } }; }
function makeB(): B { return { kind: "b", f: { count: 4660 } }; }
function pick(which: number): A | B { return which === 0 ? makeA() : makeB(); }
function make<T extends { readonly kind: string; readonly f: object }>(from: T, others: readonly T[]): T {
    const taken = others[0]!.f;
    return { ...from, f: taken };
}
const made = make<A | B>(pick(0), [pick(1)]);
if(made.kind === 'a') console.log(made.f.text.slice(1));
