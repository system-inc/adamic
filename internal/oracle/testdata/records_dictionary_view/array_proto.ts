interface MapLike<T> {
    [index: string]: T;
}

function read(source: object, key: string): unknown {
    return (source as MapLike<unknown>)[key];
}

console.log("before");
console.log(typeof read([7, 11], "__" + "proto__"));
console.log("after");
