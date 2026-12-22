interface Held {
    count: number;
}
class Slot {
    count: number = undefined!;
}
function show(value: number): void {
    console.log('show ' + String(value));
}
function run(held: Held): number {
    return (show(held.count), 1);
}
try {
    console.log(String(run(new Slot())));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
