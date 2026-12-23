type Wide = { readonly v: string | number };
namespace Text {
    export function show({ v }: Wide): string {
        return String(v);
    }
}
console.log(Text.show({ v: 4660 }) + ' ' + Text.show({ v: 'a' }));
