interface Chain {
    readonly text: string;
}
interface Base {
    readonly kind: string;
}
interface Box extends Base {
    readonly kind: 'Box';
    readonly value: string | Chain;
}
function read(value: Box | undefined): string {
    const member = value?.value;
    if(member === undefined) return 'absent';
    return typeof member === 'string' ? member : member.text;
}
const concrete = { kind: 'Box', value: 'ok' };
const source: Base = concrete;
console.log(read(source as Box));
console.log(read(undefined));
