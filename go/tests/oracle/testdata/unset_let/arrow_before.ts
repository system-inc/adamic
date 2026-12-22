class Held {
    value = 3;
}
function run(): number {
    let held: Held;
    const read = (): number => held.value;
    held = new Held();
    return read();
}
console.log(String(run()));
