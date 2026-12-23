type Held = { readonly k: number; readonly v: string } | { readonly k: number; readonly w: number };
function make<T extends { readonly k: number; readonly v?: string | number }>(from: T): T {
    return { ...from, v: 4660 };
}
const held: Held = { k: 1, v: 'hello' };
const made = make<Held>(held);
console.log('v' in made ? made.v.slice(1) : 'none');
