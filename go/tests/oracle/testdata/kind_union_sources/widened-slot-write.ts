interface A {
    kind: 'a';
    x: number | string;
}
interface B {
    kind: 'b';
    y: number;
}
interface A2 {
    kind: 'a';
    x: number;
}
function f(s: A | B): number {
    const t = s as A2 | B;
    if(s.kind === 'a') s.x = 'w';
    if(t.kind === 'a') return t.x + 1;
    return 0;
}
const a: A = { kind: 'a', x: 1 };
console.log(String(f(a)));
