interface A {
    readonly type: 'string';
}
interface B {
    readonly type: 'number';
}
interface C {
    readonly type: 'boolean';
}
interface D {
    readonly type: 'list';
}
interface E {
    readonly type: 'object';
}
interface F {
    readonly type: ReadonlyMap<string, string>;
}
type Option = A | B | C | D | E | F;
function isString(value: unknown): value is string {
    return typeof value === 'string';
}
function read(option: Option): string {
    const expectedType = isString(option.type) ? option.type : 'string';
    return expectedType;
}
const a: A = { type: 'string' };
const c: C = { type: 'boolean' };
const e: E = { type: 'object' };
const f: F = { type: new Map<string, string>() };
console.log(read(a));
console.log(read(c));
console.log(read(e));
console.log(read(f));
