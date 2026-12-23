function each<T extends { readonly 0: number }>(from: T, take: (key: keyof T) => void): void {
    take(0);
}
each<{ readonly '0': number }>({ '0': 7 }, (key: '0') => {
    console.log(key.slice(0, 1));
});
