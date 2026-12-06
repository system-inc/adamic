// One node of the CSS printer's document IR. print_doc.ts holds the arena of them.
import { stringWidth } from './string_width.ts';

export class DocNode {
    readonly kind: string;
    readonly parts: number[];
    readonly text: string;
    broken: boolean;
    private cachedWidth = -1;
    constructor(kind: string, parts: number[], text = '', broken = false) {
        this.kind = kind;
        this.parts = parts;
        this.text = text;
        this.broken = broken;
    }
    width(): number {
        if(this.cachedWidth < 0) this.cachedWidth = stringWidth(this.text);
        return this.cachedWidth;
    }
}
