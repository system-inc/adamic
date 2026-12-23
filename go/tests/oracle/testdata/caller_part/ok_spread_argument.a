function call<T extends readonly unknown[], R>(use: (...items: T) => R, ...items: T): R {
    return use(...items);
}
console.log(call((first: string, second: number) => `${first} ${second}`, 'a', 2));
