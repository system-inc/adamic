type One =
    | { readonly kind: 'a'; readonly count: number; readonly v: number; readonly on: boolean; readonly name: string }
    | { readonly kind: 'b'; readonly count: number; readonly v: string; readonly on: boolean; readonly name: string };
function put(one: One): void {
    const next = { ...one, v: 'x' };
    console.log(Object.keys(next).join() + String(JSON.stringify(next)));
    console.log(next.kind + String(next.count + 1) + next.v + String(next.on) + next.name);
}
put({ kind: 'a', count: 1, v: 4660, on: true, name: 'n' + String(1) });
put({ name: 'n' + String(2), v: 's', kind: 'b', on: false, count: 2 });
