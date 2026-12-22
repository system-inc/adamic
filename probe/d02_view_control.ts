interface Wide {
    readonly name: string;
}
interface Lied {
    readonly name: string;
    readonly count: number;
}
class Slot {
    held: string = undefined!;
}
function show(value: number): void {
    console.log('show ' + String(value));
}
function view(value: Wide): Lied {
    return value as Lied;
}
function run(lied: Lied): number {
    show(lied.count);
    return 1;
}
const slot = new Slot();
slot.held = 'x';
console.log(slot.held);
const honest: Lied = { name: 'a', count: 3 };
console.log(String(run(view(honest))));
const lying: Wide = { name: 'b' };
try {
    console.log(String(run(view(lying))));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
