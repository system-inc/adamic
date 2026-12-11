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
const held = new Map<string, ReadonlyMap<string, string>>([['k', new Map<string, string>()]]);
const inner = held.get('k');
show({ type: 'a' });
if(inner !== undefined) show({ type: inner });
