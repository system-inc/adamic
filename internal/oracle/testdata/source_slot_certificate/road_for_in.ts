// A for-in yields the slot's key, never its value.
interface Base {
    readonly kind: 'box' | 'other';
}
interface Box extends Base {
    readonly kind: 'box';
    child: { ready: boolean };
}
const raw = { kind: 'box' as const, child: { ready: true, other: 42 } };
const held: Base = raw;
const view = held as Box;
view.child = { ready: false };
console.log(String(view.child.ready));
for(const key in raw) {
    console.log(key);
}
