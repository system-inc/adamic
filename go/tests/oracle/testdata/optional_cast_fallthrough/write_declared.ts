interface Base {
    x: number;
}
interface Wider extends Base {
    y?: number;
}

function write(base: Base): void {
    const view = base as Wider;
    view.x = 2;
    console.log(String(base.x));
}

const absent: Base = { x: 1 };
write(absent);
