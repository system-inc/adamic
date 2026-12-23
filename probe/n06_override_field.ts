type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
class Base {
    readonly v: readonly number[] | string | null = 'a';
    text(): string { return String(this.v === null); }
}
class Sub extends Base {
    override readonly v: readonly number[] | null = null;
}
console.log(new Sub().text());
