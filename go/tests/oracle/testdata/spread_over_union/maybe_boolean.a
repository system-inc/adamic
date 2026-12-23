type Maybe = { readonly v: boolean | undefined };
const none: { readonly v: undefined } = { v: undefined };
const list: Maybe[] = [{ v: true }];
list.push(none);
for (const one of list) {
    const next = { ...one, v: false };
    console.log(String(next.v));
}
