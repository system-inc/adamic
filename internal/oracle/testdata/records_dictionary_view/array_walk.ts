interface MapLike<T> {
    [index: string]: T;
}

function walk(source: object): void {
    const view = source as MapLike<unknown>;
    for (const key in view) {
        if (Object.prototype.hasOwnProperty.call(view, key)) console.log(key + "=" + typeof view[key]);
    }
    console.log("length=" + typeof view["length"]);
    console.log("push=" + typeof view["push"]);
    console.log("missing=" + typeof view["missing"]);
    console.log(String(Object.hasOwn(view, "length")));
    console.log(String(Object.hasOwn(view, "push")));
    console.log(Object.keys(view).join(","));
}

walk([7, 11]);
const match = /(?<word>a)/d.exec("ba");
if (match !== null) walk(match);
