type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
class Holder { value: readonly number[] | string | null = 'a'; put(own: readonly number[] | null): void { this.value = own; } }
const holder = new Holder();
holder.put(null);
console.log(holder.value === null ? 'null' : 'there');
holder.put([1]);
console.log(holder.value === null ? 'null' : 'there');
