class Held {
    value = 3;
}
let held: Held | null;
function read(): string {
    return held === undefined ? 'undefined' : held === null ? 'null' : 'held';
}
console.log(read());
held = null;
console.log(read());
held = new Held();
console.log(read());
