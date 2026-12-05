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
function build(make: () => ReadonlyMap<string, string>): F {
    return { type: make() };
}
show({ type: 'a' });
show(build(() => new Map<string, string>()));
