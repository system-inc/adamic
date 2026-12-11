interface Entry {
    readonly id: number;
}
function read(values: readonly unknown[]): void {
    console.log(typeof values[1]);
}
const entries: (Entry | null)[] = [{ id: 1 }, null];
read(entries);
