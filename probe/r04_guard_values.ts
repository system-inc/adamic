class Held {
    value = 3;
}
let held: Held;
const inside = (): boolean => !!(held && held.value > 2);
const either = (): number => (held && held.value) || 9;
const chosen = (): string => (held && held.value > 2 ? 'big' : 'none');
console.log(String(inside()) + ' ' + String(either()) + ' ' + chosen());
held = new Held();
console.log(String(inside()) + ' ' + String(either()) + ' ' + chosen());
