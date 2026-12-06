interface Base {
    x: number;
}
interface Wider extends Base {
    y?: number;
}
interface Source {
    readonly inner: Base;
}
interface Target {
    readonly inner: Base | Wider;
}
function print(source: Source): void {
    console.log(String((source as Target).inner.x));
}
const source: Source = { inner: { x: 1 } };
print(source);
