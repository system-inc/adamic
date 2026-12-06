interface RA {
    readonly kind: 'a';
    readonly x: number;
}
interface B {
    kind: 'b';
    y: number;
}
type Mutable<T> = { -readonly [K in keyof T]: T[K] };
function f(s: Mutable<RA> | B): number {
    const t = s as RA | B;
    if(t.kind === 'a') return t.x + 1;
    return 0;
}
const a: Mutable<RA> = { kind: 'a', x: 2 };
console.log(String(f(a)));
