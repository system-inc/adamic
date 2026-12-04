const v = new Set<number | string>([0, 1]);
v.add('c');
for(const x of v) {
    console.log(String(x));
}
