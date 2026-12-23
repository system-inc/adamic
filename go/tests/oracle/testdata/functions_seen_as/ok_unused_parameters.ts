const list: readonly { readonly v: number }[] = [{ v: 1 }, { v: 2 }];
function count(): number {
    return 1;
}
console.log(list.map(count).join());
