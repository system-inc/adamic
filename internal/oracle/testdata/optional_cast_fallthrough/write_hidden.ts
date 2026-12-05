interface Base {
    x: number;
}
interface Wider extends Base {
    y?: number;
}

function write(base: Base): void {
    const view = base as Wider;
    view.y = 2;
    console.log(String(view.y));
}

const absent: Base = { x: 1 };
write(absent);
