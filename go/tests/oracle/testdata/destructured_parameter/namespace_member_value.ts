type Wide = { readonly v: string | number };
namespace Text {
    export function show({ v }: Wide): string {
        return String(v);
    }
}
const wides: readonly Wide[] = [{ v: 4660 }, { v: 'a' }];
console.log(wides.map(Text.show).join());
