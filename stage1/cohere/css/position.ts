// A position in PostCSS 8.5.16's Input: an offset, its line and its column.
export class Position {
    offset: number;
    readonly line: number;
    readonly column: number;
    constructor(offset: number, line: number, column: number) {
        this.offset = offset;
        this.line = line;
        this.column = column;
    }
}
