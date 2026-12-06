// Object.values of a plain object through the same view, in a program with no Error and no catch.
const o: { message: string } = { message: 'x' };
for(const value of Object.values(o)) {
    console.log(value);
}
