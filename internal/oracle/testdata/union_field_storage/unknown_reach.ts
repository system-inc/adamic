interface A {
    readonly type: 'string';
}
interface B {
    readonly type: ReadonlyMap<string, string>;
}
const show = function(option: A | B): void {
    const value = option.type;
    console.log(typeof value === 'string' ? value : String(value.size));
};
const a: A = { type: 'string' };
const b: B = { type: new Map<string, string>() };
show(a);
show(b);
