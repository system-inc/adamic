function flag(value: number): boolean {
    return value > 5;
}
function show(value: number): void {
    console.log('show ' + String(value));
}
function stop(value: number): never {
    throw new Error('stop ' + String(value));
}
function run(seed: number): number {
    let count: number;
    const read = (): number => {
        show(count);
        return seed;
    };
    const early = read();
    count = 7;
    return early + read() + count;
}
try {
    console.log(String(run(1)));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
