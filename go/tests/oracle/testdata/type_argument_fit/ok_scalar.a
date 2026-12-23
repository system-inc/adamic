function read<T extends string | number>(from: T): string {
    return typeof from === 'string' ? from.slice(1) : String(from);
}
console.log(read(1));
console.log(read('hello'));
console.log(read<string | number>(2));
