interface Settings {
    readonly name: string;
    readonly size: number;
}
function none<T extends object>(): Partial<T> {
    return {};
}
const got = none<Settings>();
console.log(String(got.name));
