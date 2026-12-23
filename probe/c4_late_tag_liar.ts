interface Base { readonly kind: string }
interface A { readonly kind: "a"; f: number }
interface B { readonly kind: "b"; f: number }
interface C { readonly kind: "c"; f: string }
function make(which: number): Base {
  const a: A = { kind: "a", f: 1 };
  const b: B = { kind: "b", f: 2 };
  return which === 0 ? a : b;
}
interface Late { kind?: "a" | "b" | "c"; f: string }
function bump(n: A | B): void {
  n.f = 5;
}
const n = make(0) as A | B | C;
if (n.kind !== "c") {
  bump(n);
  console.log(String(n.f));
}
const late: Late = { f: "x" };
late.kind = "a";
const seen = late as unknown as Base;
bump(seen as A | B);
console.log(late.f);
