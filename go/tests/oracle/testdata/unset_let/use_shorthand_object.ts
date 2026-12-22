class Held {
    value = 3;
}
let held: Held;
function pack(): { held: Held } {
    return { held };
}
console.log('before');
const made = pack();
held = new Held();
console.log(String(made.held.value));
