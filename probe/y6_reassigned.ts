interface A { readonly kind: "a"; readonly f: { readonly text: string } }
interface B { readonly kind: "b"; readonly f: { readonly count: number } }
function makeA(): A { return { kind: "a", f: { text: "hello" } }; }
function makeB(): B { return { kind: "b", f: { count: 4660 } }; }
function pick(which: number): A | B { return which === 0 ? makeA() : makeB(); }
function make<T extends { readonly kind: string; readonly f: object }>(first: T, second: T): T {
    let from = first;
    const kept = from.f;
    from = second;
    return { ...from, f: kept };
}
const made = make<A | B>(pick(1), pick(0));
if(made.kind === 'a') console.log(made.f.text.slice(1));
