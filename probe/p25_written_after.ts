function none<T extends object>(): Partial<T> {
    const made = {};
    return made;
}
const got: { name?: string; size?: number } = none<{ name: string; size: number }>();
got.name = 'hello';
got.size = 3;
console.log(`${got.name} ${String(got.size)}`);
