function show(value: unknown): void {
    console.log(typeof value + " " + String(value));
}
function copy(values: readonly unknown[]): readonly unknown[] {
    return values.map((value) => value);
}
const values: (string | number | boolean | null | undefined | object)[] =
    ["text", 7, true, null, undefined, { id: 1 }];
const copied = copy(values);
for (let i = 0; i < copied.length; i++) show(copied[i]);
for (const value of copied) show(value);
