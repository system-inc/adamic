class Base { static readonly v: string | number = 4660; static readonly n: number = 1; }
class Sub extends Base { static readonly own: string = 'o'; }
const bare: { readonly v: number } = { v: 1 };
type Wide = { readonly v: string | number };
function read(one: Wide): string { return String(one.v); }
console.log(read(Sub) + read(Base) + String(bare.v));
