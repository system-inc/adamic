function show(values: readonly unknown[]): void {
    console.log(typeof values);
    const value = values[0];
    console.log(String(Array.isArray(value)));
    if (Array.isArray(value)) console.log(String(value.length));
}
const tuple: [number, string] = [7, "text"];
const values: [number, string][] = [tuple];
show(values);
