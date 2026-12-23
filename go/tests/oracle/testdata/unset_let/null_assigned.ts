class Held {
    value = 3;
}
let held: Held | null;
function read(): string {
    const found = held;
    return found === null ? 'null' : String(found.value);
}
held = null;
console.log(read());
held = new Held();
console.log(read());
