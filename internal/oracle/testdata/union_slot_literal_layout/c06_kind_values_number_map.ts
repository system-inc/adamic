enum Kind {
    A,
    B,
}
const kinds: Map<string, number> = new Map(Object.entries({ a: Kind.A, b: Kind.B }));
kinds.set('c', 2);
for(const [key, value] of kinds) {
    console.log(key + ' = ' + String(value));
}
