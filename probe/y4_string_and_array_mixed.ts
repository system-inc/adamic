interface A { readonly kind: 'a'; readonly f: string }
interface B { readonly kind: 'b'; readonly f: readonly string[] }
function makeA(): A { return { kind: 'a', f: 'hello' }; }
function makeB(): B { return { kind: 'b', f: ['x', 'y'] }; }
function pick(which: number): A | B { return which === 0 ? makeA() : makeB(); }
function make<T extends { readonly kind: string; readonly f: string | readonly string[] }>(from: T, other: T): T {
    return { ...from, f: other.f };
}
const made = make<A | B>(pick(0), pick(1));
if(made.kind === 'a') console.log(made.f.toUpperCase());
