class Held {
    value = 3;
}
let held: Held;
let count: number;
function shown(given?: Held, size?: number): string {
    return (given === undefined ? 'none' : 'some') + String(size === undefined);
}
function read(): string {
    return shown(held, count);
}
console.log(read());
held = new Held();
count = 2;
console.log(read());
