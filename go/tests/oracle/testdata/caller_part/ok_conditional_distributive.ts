type Plain<T> = T extends string ? number : number;
function make<T>(from: T): { readonly v: Plain<T> } {
    return { v: 4660 };
}
console.log(String(make<string>('hello').v));
