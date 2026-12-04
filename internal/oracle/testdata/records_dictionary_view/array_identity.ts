interface MapLike<T> {
    [index: string]: T;
}

function observe(source: object): void {
    const first = source as MapLike<unknown>;
    const second = source as MapLike<unknown>;
    console.log(String(first === second));
    console.log(String(first !== second));
    if (first) console.log("truthy");
}

observe([7, 11]);
