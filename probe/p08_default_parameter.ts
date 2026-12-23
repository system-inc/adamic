function take<T>(given: Partial<T> = {}): Partial<T> {
    return given;
}
const got: string = take<string>();
console.log(got.slice(0, 1));
