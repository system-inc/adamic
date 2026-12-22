function memoize<T>(callback: () => T): () => T {
    let value: T;
    let ran = false;
    return () => {
        if(!ran) {
            value = callback();
            ran = true;
        }
        return value;
    };
}
const make = (): string | null => null;
const read = memoize(make);
console.log(read() === null ? 'null' : 'text');
console.log(read() === null ? 'null' : 'text');
