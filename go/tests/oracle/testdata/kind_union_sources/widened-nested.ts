interface A {
    kind: 'a';
    x: { v: number | string };
}
interface B {
    kind: 'b';
    y: number;
}
interface A2 {
    kind: 'a';
    x: { v: number };
}
function f(s: A | B): number {
    const t = s as A2 | B;
    if(t.kind === 'a') return t.x.v + 1;
    return 0;
}
const a: A = { kind: 'a', x: { v: 's' } };
console.log(String(f(a)));
