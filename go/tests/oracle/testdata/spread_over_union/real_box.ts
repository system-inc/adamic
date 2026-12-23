type Wide = { readonly v: string | number | boolean; readonly k: string };
const boxed: Wide = { v: 7, k: 'k' };
const counted = { ...boxed, v: 5 };
const flagged = { ...boxed, v: false };
const named: Wide = { ...boxed, v: 6 };
console.log(String(counted.v + 1) + counted.k + String(flagged.v) + String(named.v) + String(boxed.v));
