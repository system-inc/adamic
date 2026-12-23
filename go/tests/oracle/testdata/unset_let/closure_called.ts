let step: (by: number) => number;
function run(by: number): number {
    return step(by) + step(by + 1);
}
step = (by: number): number => by * 2;
console.log(String(run(3)));
