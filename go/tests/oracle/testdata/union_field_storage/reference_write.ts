interface A {
    type: 'string';
}
interface B {
    type: ReadonlyMap<string, string>;
}
function write(value: A | B): void {
    value.type = 'string';
}
const value: B = { type: new Map<string, string>() };
write(value);
