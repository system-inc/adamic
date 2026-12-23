function keep<T>(first: T, second: T): () => T {
    let value: T;
    const read = (): T => value;
    value = first;
    const before = read();
    value = second;
    return () => (before === first ? read() : first);
}
console.log(String(keep(1, 2)()) + keep('a', 'b')() + String(keep<string | undefined>('c', undefined)()));
