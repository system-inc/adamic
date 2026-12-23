async function none<T>(): Promise<Partial<T>> {
    return {};
}
const got: string = await none<string>();
console.log(got.slice(0, 1));
