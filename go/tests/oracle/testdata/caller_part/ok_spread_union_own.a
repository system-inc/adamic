interface Text {
    readonly kind: 'text';
    readonly v: string;
}
interface Name {
    readonly kind: 'name';
    readonly v: string;
}
function make<T extends { readonly v: string | number }>(from: T): T {
    return { ...from, v: from.v };
}
function held(): Text | Name {
    return { kind: 'text', v: 'hello' };
}
console.log(make<Text | Name>(held()).v.slice(1));
