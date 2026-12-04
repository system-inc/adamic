class Custom extends Error {
    field = 1;
}
console.log(String(Object.hasOwn(new Custom(), 'field')));
