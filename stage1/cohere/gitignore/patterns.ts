/*
 * Part of the port of cohere's internal/gitignore/gitignore.go to Adamic 0.1: Patterns, ignore-file
 * lines that are not a file in the tree, and CompilePatterns. gitignore.ts says what the port is and
 * where it differs from the Go.
 */

import { panic } from 'adamic';
import {
    cleanRelative,
    compileRule,
    failure,
    lastMatching,
    quote,
    type ResultType,
    trimTrailingSpaces,
} from './gitignore.ts';
import { base } from './path.ts';
import type { Rule } from './rule.ts';
import { type VerdictType, zeroSource } from './source.ts';
import { trimSuffix } from './strings.ts';

// gitignore.go: Patterns. It is a list of ignore-file lines that is not a file in the tree, read with the
// same syntax and relative to the root it is applied at: a project setting that says what to skip in the
// words a `.gitignore` would use. Within the list the last matching line decides, as within one file.
export class Patterns {
    readonly #rules: readonly Rule[];

    constructor(rules: readonly Rule[]) {
        this.#rules = rules;
    }

    // gitignore.go: (*Patterns).Ignored. It reports whether the list excludes relativePath, given relative
    // to the root it applies at, and the line that decided. Unlike a Matcher it knows nothing of
    // directories above the path: a walk applying it prunes each directory it excludes, so a path below
    // one is never asked about.
    ignored(relativePathAsGiven: string, isDirectory: boolean): VerdictType {
        const relativePath = cleanRelative(relativePathAsGiven);
        const decided = lastMatching(this.#rules, relativePath, base(relativePath), isDirectory);
        if(decided === undefined) {
            return [false, zeroSource()];
        }
        return [!decided.negated, decided.source];
    }
}

// gitignore.go: CompilePatterns. It reads lines as the lines of an ignore file named name, which is what
// each Source reports. A line holding a newline or a NUL byte cannot be an ignore-file line and is
// refused.
export function compilePatterns(lines: readonly string[], name: string): ResultType<Patterns> {
    const rules: Rule[] = [];
    for(let index = 0; index < lines.length; index++) {
        let line = lines[index] ?? panic('gitignore: a line index past the lines');
        if(line.includes('\n') || line.includes('\u0000')) {
            return failure(
                `gitignore: ${name} entry ${index + 1}, ${quote(line)}, holds a newline or a NUL byte, which no ignore-file line can`,
            );
        }
        line = trimSuffix(line, '\r');
        if(line === '' || line.startsWith('#')) {
            continue;
        }
        rules.push(compileRule(trimTrailingSpaces(line), name, index + 1, ''));
    }
    return { kind: 'Ok', value: new Patterns(rules) };
}
