type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
function read<U extends string | number>(from: { readonly v: U | undefined }): string {
    const wide: { readonly v: string | number | undefined } = from;
    return String(wide.v);
}
const maybe: { readonly v: number | undefined } = { v: 4660 };
console.log(read<number>(maybe));
