/*
 * A port of cohere's internal/gitignore/gitignore.go to Adamic 0.1. The Go is beside it in the cohere
 * submodule (cohere/internal/gitignore/gitignore.go); each piece here names the Go it reads as.
 *
 * It decides which paths a repository's ignore files exclude, the way git decides it, without running
 * git.
 *
 * It reads what gitignore(5) names for a working tree: every `.gitignore` from the repository root down,
 * each scoped to its own directory, and the repository's info/exclude: `.git/info/exclude` when `.git` is
 * a directory, and a worktree's, the one in the common directory it shares with its main checkout, when
 * `.git` is a file naming its git directory (tracked_index.ts). The user's global
 * core.excludesFile is not read: it is configuration on one machine, not the repository's, so a check that
 * read it would pass on one machine and fail on another. Matching is case sensitive, as git's is unless
 * core.ignorecase is set, which is likewise a property of a clone rather than of the repository.
 *
 * The semantics are gitignore(5)'s:
 *
 *   - Precedence, highest first: a `.gitignore` in the path's own directory, then each parent's up to the
 *     root, then info/exclude. Within one file the last matching line decides, and a `!` line re-includes.
 *   - A pattern with a `/` at its start or middle is anchored to its file's directory. One without matches
 *     a base name at any depth below it. A trailing `/` matches directories only.
 *   - Nothing below an excluded directory can be re-included: git never looks inside one, so the rule
 *     that excluded the directory decides every path under it.
 *   - Trailing spaces are dropped unless escaped, `#` starts a comment, and a backslash escapes `#`, `!`
 *     and any other byte. A file's byte order mark and each line's carriage return are not part of a
 *     pattern.
 *
 * A path git tracks is never ignored (gitignore(5): "Files already tracked by Git are not affected"), so
 * newMatcher reads the repository's index too (tracked_index.ts), and ignored answers false for a tracked
 * path and for a directory holding one, as git check-ignore does. An index the port cannot read
 * faithfully (none yet, a split index, a sparse one, or one that is not what git writes) is not guessed
 * at: the matcher decides by the ignore files alone, as before it read the index, and indexFallback says
 * why.
 *
 * What git would read differently from its documentation is refused by name rather than followed: a
 * `.gitignore` that is a symbolic link (git does not follow one inside a working tree), one larger than
 * 100 MiB (git skips it with a warning), and a line holding a NUL byte. Each is an error naming the file,
 * because skipping one would leave its patterns unapplied without a word.
 *
 * The matcher only answers. Walking, and pruning what it excludes, belong to the caller: it enters each
 * directory it descends into with enter, and asks ignored about each entry it finds there.
 *
 * Where the port differs from the Go, and why:
 *
 *   - The Go's reads through os of what is in the working tree are reads of a WorkingTreeInterface,
 *     which holds the entries the matcher looks at: ignore files, `.git` entries and symbolic links,
 *     keyed by their slash-separated path below the root. The test describes each tree in its cases,
 *     and the format walk reads one from disk (format_files/disk.ts). What lies in the git directory, a
 *     `.git` file's target and the exclude file a worktree shares, is outside the tree, and is read from
 *     the disk where the tree is (the WorkingTree's disk) with 'adamic''s file functions.
 *   - 0.1 has no exceptions, so the Go's (value, error) is a ResultType. Its other two results are
 *     tuples: (bool, Source) is a VerdictType, and strings.CutPrefix's (after, found) is [after, found].
 *   - The Go's one file is several here, one to a class: source.ts, rule.ts, matcher.ts and
 *     patterns.ts, with strings.ts for the Go strings functions it calls. This file holds the rest,
 *     which the classes share.
 *   - The Go's unexported fields are #private fields, and a Matcher's are written only while enter
 *     builds a new one, as the Go writes only its copy.
 */

import { fileStatus, panic, readTextFile, utf8Length } from 'adamic';
import { compileGlob } from './glob.ts';
import { clean, dir } from './path.ts';
import { Rule } from './rule.ts';
import { Source } from './source.ts';
import { trimPrefix, trimSuffix } from './strings.ts';

// gitignore.go: IgnoreFileName, the per-directory ignore file.
export const IgnoreFileName = '.gitignore';

// gitignore.go: ExcludeFile, the repository's own exclude file, relative to its root.
export const ExcludeFile = '.git/info/exclude';

// gitignore.go: maximumFileSize, the largest ignore file read. Git skips one past 100 MiB with a warning;
// here it is refused, since skipping it would leave every pattern in it unapplied without a word.
const maximumFileSize = 100 << 20;

// gitignore.go: ErrNestedRepository's text. An error carrying it is a refusal to enter a directory that
// is a repository of its own: its ignore files govern it, through its own newMatcher, and the parent's
// patterns do not.
export const nestedRepositoryText = 'is a repository of its own';

// An error, as the Go's error values are: its text, and whether it is ErrNestedRepository, which the Go
// tells by errors.Is.
export interface GitignoreErrorInterface {
    readonly message: string;
    readonly nestedRepository: boolean;
}

// A value or the error that stopped it: the Go's (value, error).
export type ResultType<Value> =
    | { readonly kind: 'Ok'; readonly value: Value }
    | { readonly kind: 'Error'; readonly error: GitignoreErrorInterface };

export function failure<Value>(message: string): ResultType<Value> {
    return { kind: 'Error', error: { message, nestedRepository: false } };
}

// An entry of a WorkingTree: what os.Lstat would report, and a file's contents, which os.ReadFile would.
export type EntryType =
    | { readonly kind: 'File'; readonly contents: string }
    | { readonly kind: 'Directory' }
    | { readonly kind: 'SymbolicLink'; readonly target: string }
    | { readonly kind: 'Other' };

/*
 * The working tree the matcher reads, in place of the Go's file system: root is the repository root as
 * the Go's filepath.Abs would give it, which messages about the tree show, and entries holds what is
 * there, keyed by slash-separated paths relative to the root. disk is where the tree is on the disk,
 * absolute, which the git directory is read from: the format walk's root is both, and a test's tree shows
 * a root of its own in messages while the git directory it reads is the one on the disk.
 */
export interface WorkingTreeInterface {
    readonly root: string;
    readonly disk: string;
    readonly entries: ReadonlyMap<string, EntryType>;
}

// os.Lstat: the entry itself, a symbolic link included, or undefined when nothing is there.
export function lstat(tree: WorkingTreeInterface, relative: string): EntryType | undefined {
    return tree.entries.get(relative);
}

// os.Stat: the entry a path names once its symbolic links are followed, or undefined when nothing is
// there. A link is followed within the tree, from the directory that holds it; one that leads out of the
// tree, or round more links than the kernel follows, names nothing that can be read here.
export function stat(tree: WorkingTreeInterface, relative: string): EntryType | undefined {
    let current = relative;
    for(let followed = 0; followed < 40; followed++) {
        const entry = lstat(tree, current);
        if(entry === undefined || entry.kind !== 'SymbolicLink') {
            return entry;
        }
        if(entry.target.startsWith('/')) {
            return undefined;
        }
        const parent = dir(current);
        const resolved = clean(parent === '.' ? entry.target : `${parent}/${entry.target}`);
        if(resolved === '..' || resolved.startsWith('../')) {
            return undefined;
        }
        current = resolved;
    }
    return undefined;
}

// filepath.Join(root, relative), for a message.
export function absolute(tree: WorkingTreeInterface, relative: string): string {
    return relative === '' ? tree.root : `${tree.root}/${relative}`;
}

// gitignore.go: joinRelative.
export function joinRelative(directory: string, name: string): string {
    if(directory === '') {
        return name;
    }
    return `${directory}/${name}`;
}

// gitignore.go: displayDirectory.
export function displayDirectory(directory: string): string {
    if(directory === '') {
        return 'the repository root';
    }
    return directory;
}

// gitignore.go: isCleanRelative. It reports whether a path is already what cleanRelative would make it:
// slash separated, with no empty, `.` or `..` segment and no leading or trailing slash. The Go also
// refuses a backslash on Windows, where it separates; Adamic's paths are slash separated everywhere.
function isCleanRelative(relative: string): boolean {
    if(relative === '') {
        return true;
    }
    let start = 0;
    for(let index = 0; index <= relative.length; index++) {
        if(index < relative.length && relative[index] !== '/') {
            continue;
        }
        const segment = relative.slice(start, index);
        if(segment === '' || segment === '.' || segment === '..') {
            return false;
        }
        start = index + 1;
    }
    return true;
}

// gitignore.go: cleanRelative. It normalizes a relative path to the slash form the matcher keys on, ""
// for the root. A walk passes paths already in that form, which are returned as they are.
export function cleanRelative(relative: string): string {
    if(isCleanRelative(relative)) {
        return relative;
    }
    const cleaned = clean(relative);
    if(cleaned === '.' || cleaned === '/') {
        return '';
    }
    return trimPrefix(cleaned, '/');
}

// hexDigit is one lowercase hexadecimal digit.
function hexDigit(value: number): string {
    return '0123456789abcdef'[value] ?? panic('gitignore: a hexadecimal digit past f');
}

// fmt's %q, for the text of one refusal: a double-quoted string with Go's escapes. Printable ASCII is
// itself, and the C escapes and \x are used for the rest of ASCII. Other characters are written as they
// are, which is what %q does for every printable one; a non-printable one beyond ASCII, which %q would
// spell as \u, is not distinguished here.
export function quote(text: string): string {
    let quoted = '"';
    for(const character of text) {
        const code = character.codePointAt(0) ?? panic('gitignore: a character with no code point');
        switch(character) {
            case '"':
                quoted += '\\"';
                break;
            case '\\':
                quoted += '\\\\';
                break;
            case '\u0007':
                quoted += '\\a';
                break;
            case '\b':
                quoted += '\\b';
                break;
            case '\f':
                quoted += '\\f';
                break;
            case '\n':
                quoted += '\\n';
                break;
            case '\r':
                quoted += '\\r';
                break;
            case '\t':
                quoted += '\\t';
                break;
            case '\v':
                quoted += '\\v';
                break;
            default:
                if(code < 0x20 || code === 0x7f) {
                    quoted += `\\x${hexDigit(code >> 4)}${hexDigit(code & 0xf)}`;
                }
                else {
                    quoted += character;
                }
                break;
        }
    }
    return `${quoted}"`;
}

// gitignore.go: lastMatching.
export function lastMatching(
    rules: readonly Rule[],
    relativePath: string,
    baseName: string,
    isDirectory: boolean,
): Rule | undefined {
    for(let index = rules.length - 1; index >= 0; index--) {
        const candidate = rules[index] ?? panic('gitignore: a rule index past the rules');
        if(candidate.directoryOnly && !isDirectory) {
            continue;
        }
        if(candidate.matches(relativePath, baseName)) {
            return candidate;
        }
    }
    return undefined;
}

// gitignore.go: trimTrailingSpaces. It drops the spaces ending a line, except those a backslash escapes.
// Only spaces: a trailing tab is part of the pattern.
export function trimTrailingSpaces(line: string): string {
    // spacesStart is where the current run of unescaped spaces began, or -1 outside one.
    let spacesStart = -1;
    for(let index = 0; index < line.length; index++) {
        switch(line[index] ?? '') {
            case ' ':
                if(spacesStart < 0) {
                    spacesStart = index;
                }
                break;
            case '\\':
                // The escaped byte is kept whatever it is, a space included.
                index++;
                spacesStart = -1;
                break;
            default:
                spacesStart = -1;
                break;
        }
    }
    if(spacesStart >= 0) {
        return line.slice(0, spacesStart);
    }
    return line;
}

// gitignore.go: compileRule. It reads one pattern line: an optional `!`, the pattern, and an optional
// trailing `/`.
export function compileRule(line: string, file: string, lineNumber: number, base: string): Rule {
    let pattern = line;
    let negated = false;
    if(pattern.startsWith('!')) {
        negated = true;
        pattern = pattern.slice(1);
    }
    let directoryOnly = false;
    if(pattern.endsWith('/')) {
        directoryOnly = true;
        pattern = pattern.slice(0, pattern.length - 1);
    }

    let sourcePattern = pattern;
    if(negated) {
        sourcePattern = `!${sourcePattern}`;
    }
    if(directoryOnly) {
        sourcePattern += '/';
    }

    const anchored = pattern.includes('/');
    const glob = anchored ? compileGlob(trimPrefix(pattern, '/'), true) : compileGlob(pattern, false);
    return new Rule(new Source(file, lineNumber, sourcePattern), negated, directoryOnly, anchored, base, glob);
}

// gitignore.go: readIgnoreFile. It returns a file's contents, or undefined when it does not exist. follow
// says whether a symbolic link is read through: git follows one for info/exclude and not for a
// `.gitignore` in the tree.
export function readIgnoreFile(
    tree: WorkingTreeInterface,
    relativeFile: string,
    follow: boolean,
): ResultType<string | undefined> {
    const filePath = absolute(tree, relativeFile);
    let info = lstat(tree, relativeFile);
    if(info === undefined) {
        return { kind: 'Ok', value: undefined };
    }
    if(info.kind === 'SymbolicLink') {
        if(!follow) {
            return failure(
                `gitignore: ${filePath} is a symbolic link, which git does not follow inside a working tree, so its patterns would not apply; replace it with the file it points to`,
            );
        }
        info = stat(tree, relativeFile);
        if(info === undefined) {
            return { kind: 'Ok', value: undefined };
        }
    }
    if(info.kind !== 'File') {
        return failure(`gitignore: ${filePath} is not a regular file, so it cannot be read as an ignore file`);
    }
    if(utf8Length(info.contents) > maximumFileSize) {
        return failure(
            `gitignore: ${filePath} is larger than 100 MiB, which git skips with a warning, leaving its patterns unapplied; cohere refuses it rather than skip it`,
        );
    }
    return { kind: 'Ok', value: info.contents };
}

/*
 * gitignore.go: readIgnoreFile with follow set, for an exclude file outside the tree, read from the disk
 * at its absolute path: a worktree's, in the common directory. Its contents, or undefined when nothing is
 * there to read, a symbolic link to nothing included, as git follows a link to an exclude file. fileStatus
 * follows a link as os.Stat does, and says a path it can't find is no such file; any other failure is the
 * Go's `reading` error, in 'adamic''s words rather than os's.
 */
export function readExcludeFile(filePath: string): ResultType<string | undefined> {
    const status = fileStatus(filePath);
    if(status.kind === 'Error') {
        if(status.message.endsWith(': no such file')) {
            return { kind: 'Ok', value: undefined };
        }
        return failure(`gitignore: reading ${filePath}: ${status.message}`);
    }
    if(status.type !== 'file') {
        return failure(`gitignore: ${filePath} is not a regular file, so it cannot be read as an ignore file`);
    }
    if(status.size > maximumFileSize) {
        return failure(
            `gitignore: ${filePath} is larger than 100 MiB, which git skips with a warning, leaving its patterns unapplied; cohere refuses it rather than skip it`,
        );
    }
    const contents = readTextFile(filePath);
    if(contents.kind === 'Error') {
        return failure(`gitignore: reading ${filePath}: ${contents.message}`);
    }
    return { kind: 'Ok', value: contents.text };
}

// gitignore.go: byteOrderMark, which opens a file written by an editor that marks its encoding. The Go
// sees its three bytes; a string sees one character.
const byteOrderMark = '\uFEFF';

// gitignore.go: parseRules. It compiles an ignore file's lines. file names it in every Source, and base
// is the directory its anchored patterns are relative to.
export function parseRules(contentsAsRead: string, file: string, base: string): ResultType<readonly Rule[]> {
    const contents = contentsAsRead.startsWith(byteOrderMark)
        ? contentsAsRead.slice(byteOrderMark.length)
        : contentsAsRead;
    const rules: Rule[] = [];
    const lines = contents.split('\n');
    for(let index = 0; index < lines.length; index++) {
        let line = trimSuffix(lines[index] ?? panic('gitignore: a line index past the lines'), '\r');
        if(line === '' || line.startsWith('#')) {
            continue;
        }
        if(line.includes('\u0000')) {
            return failure(`gitignore: ${file}:${index + 1} holds a NUL byte, which no pattern can contain`);
        }
        line = trimTrailingSpaces(line);
        rules.push(compileRule(line, file, index + 1, base));
    }
    return { kind: 'Ok', value: rules };
}

// gitignore.go: readTreeFile. It reads the `.gitignore` of directory, relative to the root, returning no
// rules when it has none.
export function readTreeFile(tree: WorkingTreeInterface, directory: string): ResultType<readonly Rule[]> {
    const relativeFile = joinRelative(directory, IgnoreFileName);
    const contents = readIgnoreFile(tree, relativeFile, false);
    if(contents.kind === 'Error') {
        return contents;
    }
    if(contents.value === undefined) {
        return { kind: 'Ok', value: [] };
    }
    return parseRules(contents.value, relativeFile, directory);
}
