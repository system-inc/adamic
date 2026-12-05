// The assignment's function is lowered before the cast that makes count checked, and its read stops all
// the same, as before_cast_read.ts's plain read does, where Node prints "number 8".
// A ruled negative witness (#995z2fa): before_cast_repaired.ts returns 5 in place of 'abc' and agrees with
// Node.
interface Root {
    readonly kind: 'Holder';
}
interface View extends Root {
    count: number;
}
function bump(view: View): void {
    view.count &&= 7;
}
function initial(): string | number {
    return 'abc';
}
const raw = { kind: 'Holder' as const, count: initial() };
const base: Root = raw;
bump(base as View);
const read: string | number = raw.count;
console.log(typeof read === 'number' ? `number ${read + 1}` : `string ${read}`);
