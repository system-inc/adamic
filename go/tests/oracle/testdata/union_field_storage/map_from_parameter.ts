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
function wrap(map: ReadonlyMap<string, string>): F {
    return { type: map };
}
show({ type: 'a' });
show(wrap(new Map<string, string>()));
