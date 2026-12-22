function run(seed: number): number {
    let count: number = seed;
    const zero = (count = undefined!, 0);
    return count + zero;
}
console.log(String(run(3)));
