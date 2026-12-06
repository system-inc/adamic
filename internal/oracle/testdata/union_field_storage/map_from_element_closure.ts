interface A {
    readonly type: string;
}
interface F {
    readonly type: ReadonlyMap<string, string>;
}
type Option = A | F;
function show(option: Option): void {
    const value = option.type;
    console.log(typeof value === 'string' ? value : String(value.size));
}
const makers: (() => ReadonlyMap<string, string>)[] = [() => new Map<string, string>()];
const make = makers[0];
show({ type: 'a' });
if(make !== undefined) show({ type: make() });
