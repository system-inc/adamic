interface Wide {
    readonly name: string;
}
interface Counted {
    readonly name: string;
    readonly count: number;
}
class Slot {
    held: string = undefined!;
}
function show(value: number): void {
    console.log('show ' + String(value));
}
function view(value: Wide): Counted {
    return value as Counted;
}
function run(counted: Counted): number {
    return (show(counted.count), 1);
}
const slot = new Slot();
slot.held = 'x';
console.log(slot.held);
const honest: Counted = { name: 'a', count: 3 };
console.log(String(run(view(honest))));
