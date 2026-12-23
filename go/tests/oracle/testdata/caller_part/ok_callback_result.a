function each<T, R>(items: readonly T[], use: (item: T) => R): readonly R[] {
    return items.map((item) => use(item));
}
console.log(each([1, 2], (item) => `${item}!`).join(' '));
