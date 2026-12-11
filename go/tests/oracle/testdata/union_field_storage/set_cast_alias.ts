interface A {
    readonly kind: 'a';
    readonly type: string;
}
interface F {
    readonly kind: 'f';
    readonly type: ReadonlyMap<string, string>;
}
type Option = A | F;
const a: A = { kind: 'a', type: 'ok' };
interface Base {
    readonly kind: string;
}
const payload = new Set<string>();
const set = { kind: 'f', type: payload };
function erase(x: Base): Base {
    return x;
}
function show(value: Option): void {
    const field = value.type;
    console.log(typeof field === 'string' ? field : String(field.size));
}
show(a);
show(erase(set) as Option);
