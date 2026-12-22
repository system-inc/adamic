class Held {
    value = 3;
}
let held: Held;
const read = (): number => held && held.value;
console.log('before');
console.log(String(read()));
held = new Held();
