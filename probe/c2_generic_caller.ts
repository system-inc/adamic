interface Base { readonly kind: string }
interface A { readonly kind: "a"; f: number }
interface B { readonly kind: "b"; f: number }
interface C { readonly kind: "c"; f: string }
function make(which: number): Base {
  const a: A = { kind: "a", f: 1 };
  const b: B = { kind: "b", f: 2 };
  return which === 0 ? a : b;
}
function bump(n: A | B): void {
  n.f = 5;
}
interface Holder { n: A | B | C }
function swap(h: Holder): void {
  h.n = make(1) as A | B | C;
}
const n = make(0) as A | B | C;
if (n.kind !== "c") {
  bump(n);
  console.log(String(n.f));
}
function pass<T extends A | B>(value: T): void {
  bump(value);
}
function work(h: Holder): void {
  if (h.n.kind !== "c") {
    swap(h);
    pass(h.n);
    console.log(String(h.n.f));
  }
}
work({ n: make(0) as A | B | C });
