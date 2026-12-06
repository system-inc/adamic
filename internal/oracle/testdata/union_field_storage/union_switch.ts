interface A {
    readonly type: 'string';
}
interface B {
    readonly type: ReadonlyMap<string, string>;
}
function show(option: A | B): void {
    const value = option.type;
    switch(value) {
        case 'string':
            console.log('string');
            break;
        default:
            console.log('other');
    }
}
const a: A = { type: 'string' };
const b: B = { type: new Map<string, string>() };
show(a);
show(b);
