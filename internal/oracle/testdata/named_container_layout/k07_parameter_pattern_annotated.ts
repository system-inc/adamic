function show([name, count]: [string, number]) {
    console.log(`${name} ${String(count)}`);
}
const pairs = new Map<string, [string, number]>();
pairs.set('k', ['a', 1]);
show(pairs.get('k')!);
