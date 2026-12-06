// The lie: a value without a, cast to `Opt & Need`, whose merge requires a. The read stops. Node prints undefined.
interface Opt {
    readonly kind: number;
    readonly a?: number;
}
interface Need {
    readonly a: number;
}
function view(o: Opt): Opt & Need {
    return o as Opt & Need;
}
const value: Opt = { kind: 1 };
console.log('casting');
console.log(String(view(value).a));
