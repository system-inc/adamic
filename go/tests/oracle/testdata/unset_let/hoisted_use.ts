class Held {
    value = 3;
}
function run(): number {
    let held: Held;
    held = new Held();
    return read() + read();
    function read(): number {
        return held.value;
    }
}
console.log(String(run()));
