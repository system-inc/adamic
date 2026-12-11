const t: (number | undefined)[] = [0, 1];
t.push(undefined);
for(const x of t) {
    console.log(String(x));
}
