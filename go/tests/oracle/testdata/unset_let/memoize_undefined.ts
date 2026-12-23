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
const make = (): string | undefined => undefined;
const read = memoize(make);
console.log(String(read()));
console.log(String(read()));
