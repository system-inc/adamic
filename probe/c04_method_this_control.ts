interface Held {
    count: number;
}
class Slot {
    count: number = undefined!;
    run(): number {
        show(this.count);
        return 1;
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
