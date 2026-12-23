type O = { readonly n: number };
function give<T extends { readonly v: string | O }>(from: T): T['v'] { return from.v; }
class Made { readonly base = 'x'; get v(): string { return this.base.repeat(3); } }
const s: string = give(new Made()); console.log(s);
