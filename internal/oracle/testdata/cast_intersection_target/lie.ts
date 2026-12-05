// The lie: a member whose own field is wider than the merged one. A writable alias of the value writes a number after
// the cast, and the view's read, checked against the merged string, stops there. Node runs on and prints 5.
interface Wide {
    readonly kind: number;
    readonly a: string | number;
}
interface Narrow {
    readonly a: string;
}
function view(r: Wide): Wide & Narrow {
    return r as Wide & Narrow;
}
const held: { kind: number; a: string | number } = { kind: 1, a: 's' };
const seen = view(held);
held.a = 5;
console.log('casting');
console.log(String(seen.a));
