function none<T extends object>(): Partial<T> {
    return {};
}
const got: readonly (string | undefined)[] = none<readonly string[]>();
console.log(String(got.slice(0, 1).length));
