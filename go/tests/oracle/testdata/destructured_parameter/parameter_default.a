type Wide = { readonly v: string | number };
function show({ v }: Wide = { v: 'none' }): string {
    return String(v);
}
const wides: readonly Wide[] = [{ v: 4660 }, { v: 'a' }];
console.log(wides.map(show).join());
