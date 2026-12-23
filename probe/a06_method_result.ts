function read<T extends { get(): string | number }>(from: T): string {
    return String(from.get());
}
class Count {
    get(): number {
        return 4660;
    }
}
console.log(read<Count>(new Count()));
