interface A {
    readonly type: string;
}
interface F {
    readonly type: ReadonlyMap<string, string>;
}
type Option = A | F;
const text: A = { type: 'text' };
const map: F = { type: new Map<string, string>() };
let option: Option = text;
function install(value: Option): void {
    option = value;
}
function isString(value: unknown): value is string {
    install(text);
    return typeof value === 'string';
}
function show(): string {
    const reread: string = isString(option.type) ? option.type : 'fallback';
    return reread;
}
install(text);
console.log(String(show()));
