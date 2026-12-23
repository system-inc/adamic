type Wide = { readonly v: string | number };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
class Made { get v(): string { return text + '!'; } }
const s: string = give(new Made()); console.log(s);
