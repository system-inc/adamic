class Point { x: number; constructor(x: number) { this.x = x; } }
function give<T extends { readonly v: string | Point }>(from: T): T['v'] { return from.v; }
const made: { readonly v: Point } = { v: new Point(1) }; const p: Point = give(made); p.x = 9; console.log(String(made.v.x));
