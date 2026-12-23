enum Kind {
    Text = 1,
    Count = 2,
}
function make<T extends { readonly kind: Kind }>(from: T, other: Kind): T {
    return { ...from, kind: other };
}
const made = make<{ readonly kind: Kind.Text; readonly v: string }>({ kind: Kind.Text, v: 'hello' }, Kind.Count);
console.log(made.kind === Kind.Text ? made.v : 'count');
