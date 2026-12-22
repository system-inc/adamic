class Held {
    value = 3;
}
let held: Held | null;
function show(given: Held | null): void {
    console.log(given === null ? 'null' : 'held');
}
function read(): void {
    show(held);
}
held = null;
read();
