function names<T extends { readonly v: number }>(from: T, all: readonly (keyof T)[]): readonly (keyof T)[] {
    const kept: (keyof T)[] = [];
    for (const name of all) {
        kept.push(name);
    }
    return kept;
}
console.log(String(names({ v: 7 }, ['v']).length));
