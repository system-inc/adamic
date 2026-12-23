let value: unknown;
function read(): string {
    return typeof value;
}
console.log(read());
value = 1;
console.log(read());
