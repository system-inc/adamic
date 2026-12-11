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
interface G {
    readonly type: 'listOrElement';
}
type Option = A | B | C | D | E | F | G;
function isString(value: unknown): value is string {
    return typeof value === 'string';
}
function read(option: Option): string {
    return option.type === 'listOrElement'
        ? 'element or Array'
        : option.type === 'list'
          ? 'Array'
          : isString(option.type)
            ? option.type
            : 'string';
}
const a: A = { type: 'string' };
const c: C = { type: 'boolean' };
const e: E = { type: 'object' };
const f: F = { type: new Map<string, string>() };
console.log(read(a));
console.log(read(c));
console.log(read(e));
console.log(read(f));
const list: D = { type: 'list' };
console.log(read(list));
