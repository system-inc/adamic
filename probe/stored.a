type Wide = { readonly v: string | number };
function show({ v }: Wide): string { return String(v); }
const held = { show };
const chosen: (wide: Wide) => string = show;
console.log(held.show({ v: 4660 }) + ' ' + chosen({ v: 'a' }) + ' ' + String(held.show === chosen) + ' ' + String(chosen.length));
