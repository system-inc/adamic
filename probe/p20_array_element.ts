function none<T>(): readonly Partial<T>[] {
    return [{}];
}
const got: readonly string[] = none<string>();
console.log((got[0] ?? '').slice(0, 1));
