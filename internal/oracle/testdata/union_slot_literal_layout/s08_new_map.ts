const v = new Map<string, number | string>([['a', 1]]);
v.set('b', 'two');
for(const [key, value] of v) {
    console.log(`${key} = ${String(value)}`);
}
