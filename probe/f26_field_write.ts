type O = { readonly n: number };
type Wide = { readonly v: string | O };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const text = 'ab'.repeat(2);
const st: { readonly v: string } = { v: text }; const ob: { readonly v: O } = { v: { n: 5 } };
class Cell<T extends Wide> { held: T['v']; constructor(from: T) { this.held = from.v; } put(from: T): void { this.held = from.v; } }
const cs = new Cell(st); cs.put({ v: 'later' }); const s: string = cs.held; const n: O = new Cell(ob).held;
console.log(s + String(n.n));
