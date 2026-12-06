// One token of cohere's port of postcss 8.5.16 lib/tokenize.js.
export class Token {
    readonly kind: string;
    readonly value: string;
    readonly start: number;
    readonly end: number;
    readonly inline: boolean;
    constructor(kind: string, value: string, start: number, end = -1, inline = false) {
        this.kind = kind;
        this.value = value;
        this.start = start;
        this.end = end;
        this.inline = inline;
    }
    endOrStart(): number {
        return this.end > 0 ? this.end : this.start;
    }
}
