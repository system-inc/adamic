interface Text {
    readonly kind: 'text';
    readonly v: string;
}
interface None {
    readonly kind: 'none';
}
function make<T extends { readonly kind: string; readonly v?: string }>(from: T, other: T): T {
    return { ...from, v: other.v };
}
function held(kind: 'text' | 'none'): Text | None {
    return kind === 'text' ? { kind, v: 'hello' } : { kind };
}
const made = make<Text | None>(held('text'), held('none'));
console.log(made.kind === 'text' ? made.v.slice(1) : 'none');
