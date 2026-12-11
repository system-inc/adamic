interface Base {
    x: number;
}
interface Wider extends Base {
    y?: number;
}

function print(base: Base): void {
    console.log(String((base as Wider).y));
}

const present: Wider = { x: 1, y: 2 };
const absent: Base = { x: 1 };
print(present);
print(absent);
