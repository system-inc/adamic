class Held {
    value = 3;
}
let held: Held;
const read = (): boolean => held && held.value > 2;
console.log('before');
console.log(String(read()));
held = new Held();
