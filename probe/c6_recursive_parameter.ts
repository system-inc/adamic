interface Base { readonly kind: string }
interface A { readonly kind: "a"; f: number }
interface B { readonly kind: "b"; f: number }
interface C { readonly kind: "c"; f: string }
function make(which: number): Base {
  const a: A = { kind: "a", f: 1 };
  const b: B = { kind: "b", f: 2 };
  return which === 0 ? a : b;
}
function bump(n: A | B, times: number): void {
  n.f = times;
  if (times < 3) bump(n, times + 1);
}
const n = make(0) as A | B | C;
if (n.kind !== "c") {
  bump(n, 0);
  console.log(String(n.f));
}
