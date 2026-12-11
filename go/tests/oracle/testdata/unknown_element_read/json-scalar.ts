const numbers: number[] = [3, 1, 2];
const flags: boolean[] = [true, false];
function show(a: readonly unknown[]): void {
    console.log(String(JSON.stringify(a)));
}
show(numbers);
show(flags);
