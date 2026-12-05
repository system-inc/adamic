/*
 * Part of the port of cohere's internal/gitignore/gitignore.go to Adamic 0.1: Source, the rule that
 * decided a path, and a path's answer. gitignore.ts says what the port is and where it differs from the
 * Go.
 */

// gitignore.go: Source. It is the rule that decided a path: the ignore file, relative to the repository
// root, the line in it, and the pattern as git prints it, `!` and a trailing `/` included. The zero Source
// means no rule matched.
export class Source {
    readonly file: string;
    readonly line: number;
    readonly pattern: string;

    constructor(file: string, line: number, pattern: string) {
        this.file = file;
        this.line = line;
        this.pattern = pattern;
    }

    // gitignore.go: Source.IsZero. It reports whether no rule decided.
    isZero(): boolean {
        return this.file === '';
    }

    // gitignore.go: Source.String. It is git check-ignore's verbose form, `file:line:pattern`.
    toString(): string {
        return `${this.file}:${this.line}:${this.pattern}`;
    }
}

// A path's answer: whether it is ignored, and the rule that decided, which the Go returns as
// (bool, Source). cohere's differential test names the pair verdict.
export type VerdictType = readonly [boolean, Source];

// gitignore.go: Source{}.
export function zeroSource(): Source {
    return new Source('', 0, '');
}
