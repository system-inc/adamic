class Held {
    value = 3;
}
function run(): number {
    let held: Held;
    const read = (): number => held.value;
    console.log('before');
    const early = read();
    held = new Held();
    return early + read();
}
console.log(String(run()));
