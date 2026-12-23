type Seen = { readonly index: string | number | undefined };
const match = /b/.exec('abc');
const seens: Seen[] = [];
if (match !== null) seens.push(match);
console.log(seens.map((one) => String(one.index)).join());
