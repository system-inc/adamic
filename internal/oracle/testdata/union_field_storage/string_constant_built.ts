interface A {
    readonly type: 'string';
}
interface C {
    readonly type: string;
}
interface F {
    readonly type: ReadonlyMap<string, string>;
}
type Option = A | C | F;
function show(option: Option): void {
    const value = option.type;
    console.log(typeof value === 'string' ? value : String(value.size));
}
const a: A = { type: 'string' };
const c: C = { type: `built-${String(3)}` };
const f: F = { type: new Map<string, string>([['k', 'v']]) };
show(a);
show(c);
show(f);
