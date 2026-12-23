type Plain<T> = T extends string ? number : number;
function make<T>(from: T | 1): { readonly v: Plain<T> } {
    return { v: 4660 };
}
const got: { readonly v: string } = make<never>(1);
console.log(got.v.slice(1));
