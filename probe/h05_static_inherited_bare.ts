class Base { static readonly v: number = 4660; }
class Sub extends Base { static readonly own: string = 'o'; }
type Wide = { readonly v: string | number };
const wides: Wide[] = [];
wides.push(Sub);
console.log(wides.map((one) => String(one.v)).join());
