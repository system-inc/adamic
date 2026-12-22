class Held {
    size = 3;
}
let held: Held;
function read(): string {
    return held?.size === undefined ? 'none' : 'some';
}
console.log(read());
held = new Held();
console.log(read());
