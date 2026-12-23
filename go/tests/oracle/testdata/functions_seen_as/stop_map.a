function show(one: { readonly v: string | number }): string {
    return String(one.v);
}
const list: readonly { readonly v: number }[] = [{ v: 1 }, { v: 2 }];
console.log(list.map(show).join());
