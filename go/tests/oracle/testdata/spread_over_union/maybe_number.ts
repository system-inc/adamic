type Maybe = { readonly v: number | undefined };
const none: { readonly v: undefined } = { v: undefined };
const list: Maybe[] = [{ v: 1 }];
list.push(none);
for (const one of list) {
    const next = { ...one, v: 5 };
    console.log(String(next.v + 1));
}
