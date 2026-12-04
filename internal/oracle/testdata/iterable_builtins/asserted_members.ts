/*
 * A Map handed where a collection view declares forEach and clear optional, each called through a
 * non-null assertion (#8vcnjma, wave 2): the assertion's check is a Coalesce around the member read,
 * which the rewrite reads through (ir.MethodCallee) and drops with the call, since a Map has both
 * members. forEach hands each value and key in insertion order, and clear empties the Map the caller
 * holds, as Node's do. It is .ts, since .a refuses the non-null assertion.
 */
function drain(collection: {
    forEach?: (action: (value: number, key: string) => void) => void;
    clear?: () => void;
}): string {
    const seen: string[] = [];
    collection.forEach!(function(value: number, key: string): void {
        seen.push(`${key}=${String(value * 2)}`);
    });
    collection.clear!();
    return seen.join(' ');
}
const counts = new Map<string, number>();
for(let index = 1; index <= 3; index++) {
    counts.set(`k${String(index)}`, index);
}
console.log(drain(counts));
console.log(String(counts.size));
