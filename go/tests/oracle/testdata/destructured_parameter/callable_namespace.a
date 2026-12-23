type Wide = { readonly v: string | number };
function show({ v }: Wide): string {
    return show.prefix + String(v);
}
namespace show {
    export const prefix = '#';
}
console.log(show({ v: 4660 }) + ' ' + show({ v: 'a' }));
