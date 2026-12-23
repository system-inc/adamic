function read<T extends () => string | number>(from: T): string {
    return String(from());
}
const held: () => number = () => 4660;
console.log(read<() => number>(held));
