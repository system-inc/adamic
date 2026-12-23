type Wide = { readonly v: string | number };
function* each({ v }: Wide): Generator<string> { yield String(v); }
function run(use: (wide: Wide) => Generator<string>): void {
    for (const text of use({ v: 4660 })) {
        console.log(text);
    }
}
run(each);
