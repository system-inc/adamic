// Compiler's pin (#2v3xtgm): an array handed on as object, cast to MapLike<unknown> as tsc casts a package.json's
// exports (moduleSpecifiers.ts:1109). All three runs read its "0" by key.
interface MapLike<T> {
    [index: string]: T;
}
function first(exports: object): unknown {
    return (exports as MapLike<unknown>)['0'];
}

const files: string[] = ['a.js', 'b.js'];
console.log('before');
console.log(typeof first(files));
console.log('after');
