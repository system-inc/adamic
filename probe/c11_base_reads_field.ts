type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
class Base {
    readonly from: Wide = { v: 'a' };
    text(): string { return String(this.from.v); }
}
class Sub extends Base {
    override readonly from: Bare = held;
}
console.log(new Sub().text());
