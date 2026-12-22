class Link {
    next: Link = undefined!;
    constructor(readonly name: string) {}
}
function take(link: Link): string {
    return link.name;
}
const first = new Link('a');
const second = new Link('b');
for(let index = 0; index < 3; index++) {
    const said = index === 1 && (first.next = second, true) ? take(first.next) : 'none';
    console.log(said);
}
const after = first.next === undefined || take(first.next);
console.log(String(after));
