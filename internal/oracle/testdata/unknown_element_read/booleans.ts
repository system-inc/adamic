function show(values: readonly unknown[]): void {
    for (let i = 0; i < values.length; i++) {
        const value = values[i];
        console.log(typeof value + " " + String(value));
    }
}
const values: boolean[] = [true, false];
show(values);
