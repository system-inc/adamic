class Held {
    value = 3;
}
let held: Held | null;
function read(): string {
    return held === null ? 'null' : 'not null';
}
function use(): number {
    const found = held;
    return found === null ? 0 : found.value;
}
console.log(read());
held = null;
console.log(read() + String(use()));
held = new Held();
console.log(read() + String(use()));
