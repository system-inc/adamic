class Held {
    value = 3;
}
let first: Held;
let second: Held;
const read = (): Held => first || second;
console.log('before');
console.log(read() === undefined ? 'unset' : 'set');
second = new Held();
console.log(String(read().value));
