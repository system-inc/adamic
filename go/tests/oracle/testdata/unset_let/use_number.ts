function run(seed: number): number {
    let count: number;
    const read = (): number => {
        console.log('before');
        console.log('show ' + String(count));
        return seed;
    };
    const early = read();
    count = 7;
    return early + read() + count;
}
console.log(String(run(1)));
