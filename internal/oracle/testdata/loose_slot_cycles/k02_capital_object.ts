interface Node {
    name: string;
    self: object | undefined;
}
const a: Node = { name: 'a', self: undefined };
a.self = a;
console.log(a.name);
