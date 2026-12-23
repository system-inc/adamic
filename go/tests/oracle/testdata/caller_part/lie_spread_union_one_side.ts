interface Text {
    readonly kind: 'text';
    readonly v: string;
}
interface None {
    readonly kind: 'none';
}
function make<T extends { readonly kind: string }>(from: T): T {
    return { ...from, v: 4660 };
}
function start(): Text | None {
    return { kind: 'text', v: 'hello' };
}
const made = make<Text | None>(start());
console.log(made.kind === 'text' ? made.v.slice(1) : 'none');
