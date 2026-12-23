type Wide = { readonly v: string | number };
function* each({ v }: Wide): Generator<string> {
    yield String(v);
}
for(const text of each({ v: 4660 })) {
    console.log(text);
}
