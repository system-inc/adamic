const held: { readonly v: readonly number[] | null } = { v: null };
const all: readonly (readonly number[] | string | null)[] = [held.v, 'a'];
console.log(all.map((one) => (one === null ? 'null' : 'there')).join());
