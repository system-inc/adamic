const list: readonly { readonly v: number }[] = [{ v: 1 }, { v: 2 }];
list.forEach((one: { readonly v: string | number }) => {
    console.log(String(one.v));
});
