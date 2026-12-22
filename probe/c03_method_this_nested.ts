interface Held {
    count: number;
}
class Slot {
    count: number = undefined!;
    run(): number {
        return (show(this.count), 1);
    }
}
function show(value: number): void {
    console.log('show ' + String(value));
}
try {
    console.log(String(new Slot().run()));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
