function none<T extends object>(): readonly Partial<T>[] {
    return [{}, {}];
}
const got: readonly Partial<Record<string, number>>[] = none<Record<string, number>>();
const key = ['a', 'b'].join('');
for (const one of got) console.log(String(one[key] ?? 7));
