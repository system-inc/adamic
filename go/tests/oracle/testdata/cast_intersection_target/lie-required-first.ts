// The lie: a value without a, cast to `Need & Opt`, whose merge requires a. The read stops. Node prints undefined.
interface Opt {
    readonly kind: number;
    readonly a?: number;
}
interface Need {
    readonly a: number;
}
function view(o: Opt): Need & Opt {
    return o as Need & Opt;
}
const value: Opt = { kind: 1 };
console.log('casting');
console.log(String(view(value).a));
