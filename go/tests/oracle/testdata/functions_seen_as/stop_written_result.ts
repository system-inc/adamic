const held: { readonly v: number } = { v: 1 };
const make: () => { readonly v: string | number } = (): { readonly v: number } => held;
console.log(String(make().v));
