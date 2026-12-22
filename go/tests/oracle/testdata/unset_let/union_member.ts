type Shape = { kind: 'dot' } | { kind: 'line'; size: number };
let shape: Shape;
function size(): number {
    return shape.kind === 'line' ? shape.size : 0;
}
shape = { kind: 'dot' };
const first = size();
shape = { kind: 'line', size: 4 };
console.log(String(first) + String(size()));
