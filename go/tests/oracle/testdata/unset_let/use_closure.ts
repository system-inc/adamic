let step: () => number;
function read(): number {
    return step();
}
console.log('before');
console.log(String(read()));
step = (): number => 4;
