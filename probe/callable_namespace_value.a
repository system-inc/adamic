type Wide = { readonly v: string | number };
function show({ v }: Wide): string { return show.prefix + String(v); }
namespace show {
    export const prefix = '#';
}
const wides: readonly Wide[] = [{ v: 4660 }, { v: 'a' }];
console.log(wides.map(show).join());
