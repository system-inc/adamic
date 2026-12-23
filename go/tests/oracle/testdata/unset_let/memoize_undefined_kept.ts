// The assigned undefined goes where no slot says it's welcome, a const and an array, so only the let's own instance does.
function memoize<T>(callback: () => T, seen: T[]): () => T {
    let value: T;
    let ran = false;
    return () => {
        if(!ran) {
            value = callback();
            ran = true;
        }
        const held = value;
        seen.push(value);
        return held;
    };
}
const make = (): string | undefined => undefined;
const names: (string | undefined)[] = [];
const read = memoize(make, names);
console.log(String(read()));
console.log(String(read()) + ' ' + String(names.length));
const count = (): number | undefined => undefined;
const numbers: (number | undefined)[] = [];
const next = memoize(count, numbers);
console.log(String(next()) + ' ' + String(numbers.length));
