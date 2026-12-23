interface Known {
    readonly a: string;
    readonly b: number;
}
function names<T extends Known>(from: T, key: keyof T & string): string {
    return key;
}
console.log(names<Known>({ a: 'x', b: 1 }, 'a'));
