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

function show(option: Option): void {
    const value = option.type;
    console.log(String(typeof value === 'string'));
    console.log(String(value === 'string'));
    console.log(String(value !== 'number'));
    if(typeof value === 'string')
        switch(value) {
            case 'string':
                console.log('text');
                break;
            case 'number':
                console.log('numeric');
                break;
            case 'boolean':
                console.log('flag');
                break;
            case 'list':
                console.log('list');
                break;
            case 'object':
                console.log('object');
                break;
            default:
                console.log('other');
        }
    if(typeof value !== 'string') console.log(String(value.size));
}

const a: A = { type: 'string' };
const b: B = { type: 'number' };
const c: C = { type: 'boolean' };
const d: D = { type: 'list' };
const e: E = { type: 'object' };
const f: F = { type: new Map<string, string>() };
show(a);
show(b);
show(c);
show(d);
show(e);
show(f);
