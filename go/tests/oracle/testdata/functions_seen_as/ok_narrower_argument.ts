function show(one: { readonly v: number }): string {
    return String(one.v + 1);
}
const list: readonly { readonly v: number }[] = [{ v: 1 }, { v: 2 }];
console.log(list.map(show).join());
