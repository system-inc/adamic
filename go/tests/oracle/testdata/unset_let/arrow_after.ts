function run(seed: number): number {
    let count: number;
    if(seed > 0) {
        count = 7;
    }
    else {
        count = 8;
    }
    const read = (): number => count + seed;
    return read();
}
console.log(String(run(1)));
