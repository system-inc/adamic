/*
 * Part of the port of cohere's internal/gitignore/gitignore.go to Adamic 0.1: Matcher, one directory's
 * view of the rules, and New, which makes the root's. gitignore.ts says what the port is and where it
 * differs from the Go.
 */

import { panic } from 'adamic';
import {
    absolute,
    cleanRelative,
    displayDirectory,
    ExcludeFile,
    failure,
    joinRelative,
    lastMatching,
    lstat,
    nestedRepositoryText,
    parseRules,
    readExcludeFile,
    readIgnoreFile,
    readTreeFile,
    type ResultType,
    stat,
    type WorkingTreeInterface,
} from './gitignore.ts';
import { base, dir, join } from './path.ts';
import type { Rule } from './rule.ts';
import { type VerdictType, zeroSource } from './source.ts';
import { cutPrefix } from './strings.ts';
import { excludeFileOf, noIndexText, readRepositoryIndex, type TrackedIndex } from './tracked_index.ts';

/*
 * gitignore.go: Matcher. It is one directory's view of a repository's ignore rules: those of every
 * ignore file from the root down to that directory. It is never modified once made, so a walk may keep
 * one per directory and share them freely.
 *
 * files are the rule lists of each `.gitignore` from the root down, root first. exclude is
 * info/exclude's. excludedBy is the rule that excluded this directory or one above it. It decides every
 * path below that the index does not track.
 *
 * index is every path the repository's index tracks, shared by every matcher enter makes, and undefined
 * when it was not read. indexFile is the index read or looked for, '' for a root with no `.git`, and
 * indexFallback is why no tracked path was read from it, '' when they were.
 */
export class Matcher {
    readonly #tree: WorkingTreeInterface;
    #directory: string;
    #files: (readonly Rule[])[];
    #exclude: readonly Rule[];
    #excludedBy: Rule | undefined;
    readonly #index: TrackedIndex | undefined;
    readonly #indexFile: string;
    readonly #indexFallback: string;

    constructor(
        tree: WorkingTreeInterface,
        directory: string,
        files: (readonly Rule[])[],
        exclude: readonly Rule[],
        excludedBy: Rule | undefined,
        index: TrackedIndex | undefined,
        indexFile: string,
        indexFallback: string,
    ) {
        this.#tree = tree;
        this.#directory = directory;
        this.#files = files;
        this.#exclude = exclude;
        this.#excludedBy = excludedBy;
        this.#index = index;
        this.#indexFile = indexFile;
        this.#indexFallback = indexFallback;
    }

    // gitignore.go: (*Matcher).Root, the repository root the matcher reads.
    root(): string {
        return this.#tree.root;
    }

    // gitignore.go: (*Matcher).Directory, the directory this matcher answers for, relative to the root, ""
    // for the root itself.
    directory(): string {
        return this.#directory;
    }

    // gitignore.go: (*Matcher).IndexFile, the repository's index the matcher read or looked for, '' for a
    // root holding no `.git`, whose matcher never looks for one.
    indexFile(): string {
        return this.#indexFile;
    }

    // gitignore.go: (*Matcher).IndexFallback, why the matcher read no tracked paths from the repository's
    // index, after one of tracked_index.ts's Err texts, and '' when it read them, where the Go's is nil. A
    // matcher that fell back decides by the ignore files alone.
    indexFallback(): string {
        return this.#indexFallback;
    }

    // gitignore.go: (*Matcher).Excluded. It reports whether this directory, or one above it, is excluded,
    // and by which rule. A walk that entered one anyway gets the same answer for everything inside that the
    // index does not track: ignored answers false for a tracked path, and for a directory holding one,
    // whatever excluded the directory above.
    excluded(): VerdictType {
        if(this.#excludedBy === undefined) {
            return [false, zeroSource()];
        }
        return [true, this.#excludedBy.source];
    }

    /*
     * gitignore.go: (*Matcher).Enter. It returns the matcher for relativeDirectory, which is this
     * matcher's directory or one below it, slash separated and relative to the root.
     *
     * It reads each `.gitignore` between the two once, and stops reading at a directory that is itself
     * excluded, as git does: the rule that excluded it then decides everything below. A directory holding
     * a `.git` is refused as a nested repository, and an ignore file that cannot be read faithfully (a
     * symbolic link, which git does not follow in a tree; one too large) is an error naming it, never
     * skipped.
     */
    enter(relativeDirectoryAsGiven: string): ResultType<Matcher> {
        const relativeDirectory = cleanRelative(relativeDirectoryAsGiven);
        if(relativeDirectory === this.#directory) {
            return { kind: 'Ok', value: this };
        }
        let [remainder, below] = cutPrefix(relativeDirectory, this.#directory);
        if(this.#directory !== '') {
            [remainder, below] = cutPrefix(remainder, '/');
        }
        if(!below || remainder === '') {
            return failure(`gitignore: ${relativeDirectory} is not below ${displayDirectory(this.#directory)}`);
        }

        // The Go copies the matcher and cuts its files' capacity, so appending copies them: the copy here
        // is a new Matcher over a copy of the list.
        const entered = new Matcher(
            this.#tree,
            this.#directory,
            this.#files.slice(),
            this.#exclude,
            this.#excludedBy,
            this.#index,
            this.#indexFile,
            this.#indexFallback,
        );
        for(const name of remainder.split('/')) {
            const child = joinRelative(entered.#directory, name);
            if(lstat(this.#tree, joinRelative(child, '.git')) !== undefined) {
                return {
                    kind: 'Error',
                    error: {
                        message: `gitignore: ${absolute(this.#tree, child)} ${nestedRepositoryText}`,
                        nestedRepository: true,
                    },
                };
            }
            entered.#directory = child;
            if(entered.#excludedBy !== undefined) {
                continue;
            }
            const decided = entered.decide(child, base(child), true, entered.#files.length);
            if(decided !== undefined && !decided.negated) {
                entered.#excludedBy = decided;
                continue;
            }
            const rules = readTreeFile(this.#tree, child);
            if(rules.kind === 'Error') {
                return rules;
            }
            entered.#files.push(rules.value);
        }
        return { kind: 'Ok', value: entered };
    }

    /*
     * gitignore.go: (*Matcher).Ignored. It reports whether relativePath, an entry of this matcher's
     * directory given relative to the root, is excluded, and the rule that decided. A rule that
     * re-included the path is reported with false.
     *
     * A path the index tracks, or a directory holding one, is not ignored and no rule decided it, which is
     * git check-ignore's answer for it (`::` in its verbose form). A walk that prunes what ignored excludes
     * therefore enters such a directory even when a rule excludes it, and asks about each entry there: the
     * tracked ones read not ignored, and the rest read ignored by the rule that excluded the directory.
     *
     * isDirectory says whether the path is a directory, which is what a pattern with a trailing `/` asks;
     * a symbolic link to a directory is not one, as git does not follow it. Asking about a path outside
     * this directory is a programming error and panics, because the answer would silently leave out the
     * ignore files between the two.
     */
    ignored(relativePathAsGiven: string, isDirectory: boolean): VerdictType {
        const relativePath = cleanRelative(relativePathAsGiven);
        let parent = dir(relativePath);
        if(parent === '.') {
            parent = '';
        }
        if(parent !== this.#directory) {
            panic(
                `gitignore: asked about ${relativePath} through the matcher for ${displayDirectory(this.#directory)}; Enter its directory first`,
            );
        }
        if(this.#index !== undefined && this.#index.tracks(relativePath)) {
            return [false, zeroSource()];
        }
        if(this.#excludedBy !== undefined) {
            return [true, this.#excludedBy.source];
        }
        const decided = this.decide(relativePath, base(relativePath), isDirectory, this.#files.length);
        if(decided === undefined) {
            return [false, zeroSource()];
        }
        return [!decided.negated, decided.source];
    }

    /*
     * gitignore.go: (*Matcher).IgnoredPath. It is ignored for a path anywhere below this matcher's
     * directory: it enters the directories in between first, reading their ignore files, so the answer
     * names a nested file's line when one decides. It is for a question about one path, such as
     * explaining why a file was left out; a walk enters each directory itself and asks ignored, which
     * reads every ignore file once.
     */
    ignoredPath(relativePathAsGiven: string, isDirectory: boolean): ResultType<VerdictType> {
        const relativePath = cleanRelative(relativePathAsGiven);
        let parent = dir(relativePath);
        if(parent === '.') {
            parent = '';
        }
        const scope = this.enter(parent);
        if(scope.kind === 'Error') {
            return scope;
        }
        return { kind: 'Ok', value: scope.value.ignored(relativePath, isDirectory) };
    }

    // gitignore.go: (*Matcher).decide. It is the rule that decides relativePath among the first fileCount
    // tree files and info/exclude, or undefined: the deepest file first, the last line of each first,
    // info/exclude last.
    decide(relativePath: string, baseName: string, isDirectory: boolean, fileCount: number): Rule | undefined {
        for(let fileIndex = fileCount - 1; fileIndex >= 0; fileIndex--) {
            const rules = this.#files[fileIndex] ?? panic('gitignore: a file index past the files read');
            const decided = lastMatching(rules, relativePath, baseName, isDirectory);
            if(decided !== undefined) {
                return decided;
            }
        }
        return lastMatching(this.#exclude, relativePath, baseName, isDirectory);
    }
}

// gitignore.go: New. It reads a repository's root `.gitignore`, its info/exclude, and its index, when it
// holds a `.git` of either kind: a worktree's info/exclude is the one it shares with its main checkout
// (excludeFileOf). An index it cannot read is a fallback, said by indexFallback, never an error.
export function newMatcher(tree: WorkingTreeInterface): ResultType<Matcher> {
    const files: (readonly Rule[])[] = [];
    const rules = readTreeFile(tree, '');
    if(rules.kind === 'Error') {
        return rules;
    }
    files.push(rules.value);

    const git = stat(tree, '.git');
    if(git === undefined) {
        const fallback = `${noIndexText}: ${tree.disk} holds no .git`;
        return { kind: 'Ok', value: new Matcher(tree, '', files, [], undefined, undefined, '', fallback) };
    }
    const marker = join(tree.disk, '.git');
    const read = readRepositoryIndex(marker, git.kind === 'Directory');
    const [excludePath, excludeName] = excludeFileOf(marker, git.kind === 'Directory');
    if(excludePath === '') {
        return {
            kind: 'Ok',
            value: new Matcher(tree, '', files, [], undefined, read.index, read.file, read.fallback),
        };
    }
    // info/exclude lives outside the tree, so a symbolic link to it is followed, as git follows it. A `.git`
    // directory's is read from the tree, where it is one of the entries; a `.git` file's from the disk.
    const contents = git.kind === 'Directory' ? readIgnoreFile(tree, ExcludeFile, true) : readExcludeFile(excludePath);
    if(contents.kind === 'Error') {
        return contents;
    }
    const parsed = parseRules(contents.value ?? '', excludeName, '');
    if(parsed.kind === 'Error') {
        return parsed;
    }
    return {
        kind: 'Ok',
        value: new Matcher(tree, '', files, parsed.value, undefined, read.index, read.file, read.fallback),
    };
}
