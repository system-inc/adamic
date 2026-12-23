let cache: number;
function read(): string {
    return cache === undefined ? 'unset' : 'set';
}
console.log(read());
cache = 0;
console.log(read());
