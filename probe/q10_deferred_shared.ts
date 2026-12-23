function none<T extends object>(give: boolean): Partial<T> {
    const made = {};
    return give ? made : {};
}
const a: { name?: string } = none<{ name: string }>(true);
const b: { name?: number } = none<{ name: number }>(false);
a.name = 'hello';
b.name = 4660;
console.log(`${a.name} ${String(b.name)}`);
