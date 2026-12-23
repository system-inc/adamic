interface Known {
    readonly a: string;
    readonly b: string;
}
function pick<K extends keyof Known>(known: Known, key: K): Known[K] {
    return known[key];
}
function fixed<K extends keyof Known>(key: K): Known[K] {
    return `${key}!`;
}
const known: Known = { a: 'first', b: 'second' };
console.log(`${pick(known, 'a')} ${fixed('b')}`);
