/*
 * Part of the port of cohere's internal/gitignore/gitignore.go to Adamic 0.1: rule, one compiled
 * pattern line. gitignore.ts says what the port is and where it differs from the Go.
 */

import type { Glob } from './glob.ts';
import type { Source } from './source.ts';
import { cutPrefix } from './strings.ts';

// gitignore.go: rule, one compiled pattern line.
//
// anchored is a pattern matched against the path below base rather than against a base name. base is
// the directory of the file the rule came from, relative to the root, "" at the root.
export class Rule {
    readonly source: Source;
    readonly negated: boolean;
    readonly directoryOnly: boolean;
    readonly anchored: boolean;
    readonly base: string;
    readonly glob: Glob;

    constructor(source: Source, negated: boolean, directoryOnly: boolean, anchored: boolean, base: string, glob: Glob) {
        this.source = source;
        this.negated = negated;
        this.directoryOnly = directoryOnly;
        this.anchored = anchored;
        this.base = base;
        this.glob = glob;
    }

    // gitignore.go: (*rule).matches.
    matches(relativePath: string, baseName: string): boolean {
        if(!this.anchored) {
            return this.glob.matches(baseName, false);
        }
        let below = relativePath;
        if(this.base !== '') {
            const [after, ok] = cutPrefix(relativePath, `${this.base}/`);
            if(!ok) {
                return false;
            }
            below = after;
        }
        return this.glob.matches(below, true);
    }
}
