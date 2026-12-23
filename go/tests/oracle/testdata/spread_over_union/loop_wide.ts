type Wide = { readonly v: string | number; readonly n: number };
let next: Wide = { v: 0, n: 7 };
for (let index = 0; index < 5; index++) {
    next = { ...next, v: index % 2 === 0 ? 'x' + String(index) : index };
}
console.log(String(next.v) + String(next.n));
