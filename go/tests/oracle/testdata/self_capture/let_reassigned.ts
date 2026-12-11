function run(): string {
    let step = (n: number): number => (n === 0 ? 0 : step(n - 1) + 1);
    const first = step(4);
    step = (n: number): number => n * 10;
    return String(first) + ' ' + String(step(4));
}
console.log(run());
