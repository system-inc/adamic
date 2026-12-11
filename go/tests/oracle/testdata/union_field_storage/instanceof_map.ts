interface A {
    readonly type: 'string';
}
interface B {
    readonly type: ReadonlyMap<string, string>;
}
function show(option: A | B): void {
    const value = option.type;
    console.log(String(value instanceof Map));
}
const a: A = { type: 'string' };
const b: B = { type: new Map<string, string>() };
show(a);
show(b);
