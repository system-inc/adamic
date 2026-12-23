type Wide = { readonly v: readonly number[] | string | null };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1] };
const list: readonly Bare[] = [held, full];
const show = (one: Wide): string => String(one.v === null) + String(one.v === undefined);
class Base {
    make(): Wide { return { v: 'a' }; }
    text(): string { return show(this.make()); }
}
class Sub extends Base {
    override make(): Bare { return held; }
}
console.log(new Sub().text());
