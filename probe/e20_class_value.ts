class Point { readonly x: number; constructor(x: number) { this.x = x; } twice(): number { return this.x * 2; } }
type Wide = { readonly v: string | Point };
function give<T extends Wide>(from: T): T['v'] { return from.v; }
const p: Point = give({ v: new Point(4) }); console.log(String(p.twice()));
