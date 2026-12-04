function show(value: unknown): void {
    console.log(`${typeof value} ${String(value)}`);
}
function read(values: readonly unknown[]): void {
    for(let i = 0; i < values.length; i++) show(values[i]);
    for(const value of values) show(value);
    values.map(function(value): number {
        show(value);
        return 1;
    });
    values.every(function(value): boolean {
        show(value);
        return true;
    });
    values.forEach(show);
}
const array: string[] = ['left', 'right'];
const values: (string | number | boolean | null | undefined | object)[] = [
    'text',
    7,
    true,
    null,
    undefined,
    { id: 1 },
    array,
];
read(values);
