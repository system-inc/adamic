function show(values: readonly unknown[]): void {
    for (let i = 0; i < values.length; i++) {
        const value = values[i];
        console.log(typeof value + " " + String(value));
    }
}
const values: number[] = [7, -2.5];
show(values);
