// A raw value PostCSS keeps beside a node's cleaned one, and the SCSS text it was rewritten from.
export class RawValue {
    raw: string;
    readonly value: string;
    scss: string | undefined = undefined;
    constructor(raw: string, value: string) {
        this.raw = raw;
        this.value = value;
    }
}
