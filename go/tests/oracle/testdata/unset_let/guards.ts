class Held {
    value = 3;
    items: number[] = [1, 2];
}
let held: Held;
let other: Held;
let items: number[];
let step: (by: number) => number;
let count: number;
let text: string;
function show(name: string): void {
    const seen: string[] = [];
    if (held && held.value > 2) seen.push('if');
    if (!(held && held.value > 2)) seen.push('not');
    if (held && other && held.value === other.value) seen.push('both');
    if ((held && held.value > 2) || (items && items.length > 1)) seen.push('or');
    if (held && held.items.length) seen.push('number');
    if (items && items.length > 1 && step && step(1) === 2) seen.push('chain');
    if (count && count > 2) seen.push('count');
    if (count !== undefined && count > 2) seen.push('defined');
    if (text !== undefined && text.length > 1) seen.push('text');
    seen.push(held && held.value > 2 ? 'yes' : 'no');
    for (let turn = 0; held && turn < held.value; turn += 1) seen.push('for');
    let left = 2;
    while (items && items.length > 1 && left > 0) left -= 1;
    seen.push(String(left));
    console.log(name + ': ' + seen.join(' '));
}
show('unset');
held = new Held();
show('held');
other = held;
items = [1, 2, 3];
step = by => by + 1;
count = 7;
text = 'set';
show('set');
