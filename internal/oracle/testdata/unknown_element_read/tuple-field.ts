interface Holder {
    pair: [number, string];
}
const objects: Holder[] = [{ pair: [1, 'a'] }];
function show(a: readonly unknown[]): void {
    console.log(String(JSON.stringify(a[0])));
}
show(objects);
