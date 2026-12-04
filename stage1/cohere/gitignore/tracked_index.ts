/*
 * A port of cohere's internal/gitignore/tracked_index.go to Adamic 0.1: the paths a repository's index
 * tracks, which are never ignored, read from the index git writes; the git directory a repository's `.git`
 * names; and the directory its worktrees share. gitignore.ts says what the port is and where it differs
 * from the Go.
 *
 * What is read here lies outside the working tree, in the git directory, so it is read from the disk with
 * 'adamic''s readTextFile and readBinaryFile, at the absolute paths the Go reads, and never from the
 * WorkingTree's entries. Where the port differs from the Go, and why:
 *
 *   - A failure the Go reports with os's words is reported with 'adamic''s, which differ (`cannot read
 *     <path>: no such file` where Go says `open <path>: no such file or directory`), and 'adamic' calls a
 *     path through a file (ENOTDIR) no such file, where Go's fs.ErrNotExist is ENOENT alone. No case
 *     reaches either: the tests run as root, and no git directory is a file.
 *   - An index's paths are bytes, and Go keeps them so. Here each is decoded as UTF-8 (decodeUtf8), the
 *     encoding every path the matcher is asked about arrives in, and they are ordered by code point, which
 *     is UTF-8's byte order (compareCodePoints). A path git tracks whose bytes aren't UTF-8 decodes with
 *     U+FFFD in place of each bad sequence, so it matches no path asked about, as in the Go.
 *   - Version 4's prefix lengths are numbers, exact to 2^53, where the Go's are uint64s that refuse an
 *     encoding past 2^64. Either is far past any path, so both refuse it with the same words.
 *   - The digests are sha.ts's, since 'adamic' has none.
 *   - TrackedPaths and IndexFile, which nothing the port runs calls, and each entry's mode, which only
 *     TrackedIgnoredDigest reads, are left out.
 */

import { panic, readBinaryFile, readTextFile } from 'adamic';
import { ExcludeFile, failure, quote, type ResultType } from './gitignore.ts';
import { clean, dir, join } from './path.ts';
import { sha1Sum, sha256Sum } from './sha.ts';
import { compareCodePoints, cutPrefix, decodeUtf8, equalFold, trimSpace } from './strings.ts';

// tracked_index.go: ErrNoIndex, ErrSplitIndex, ErrSparseIndex and ErrMalformedIndex, by their text: why a
// matcher read no tracked paths from the repository's index. A matcher that fell back decides by the ignore
// files alone, as it did before it read the index, and says why in its indexFallback.
//
// noIndexText is a root with no `.git`, a repository with no index yet, or an index that could not be read.
export const noIndexText = 'no index says what is tracked';

// splitIndexText is an index whose `link` extension keeps most entries in a shared index.
const splitIndexText = 'is a split index, whose entries live partly in a shared index this reader does not merge';

// sparseIndexText is an index holding sparse directory entries, each standing for every path below a
// directory without naming one.
const sparseIndexText = 'is a sparse index, whose directory entries name no path below them';

// malformedIndexText is a file that is not an index git writes.
const malformedIndexText = 'is not an index git writes';

// tracked_index.go: indexSignature, "DIRC" ("dircache"), which opens every index, as bytes.
const indexSignature = [0x44, 0x49, 0x52, 0x43];

// tracked_index.go: indexEntryStatBytes, the stat data and mode opening every entry: ten 32-bit fields.
const indexEntryStatBytes = 40;

// tracked_index.go: the entry flags' bits: the extended flag, which says a second 16-bit word of flags
// follows, and the name's length, which saturates at its mask for a longer name.
const indexFlagExtended = 0x4000;
const indexFlagNameLength = 0x0fff;

// tracked_index.go: indexModeDirectory, a sparse directory entry's object type, a tree's, in the mode's top
// four bits.
const indexModeDirectory = 0o040000;

// The largest prefix length version 4's encoding holds before the Go's uint64 overflows: (2^64 - 1) >> 7.
const varintLimit = 2 ** 57 - 1;

/*
 * tracked_index.go: trackedIndex. It is every path a repository's index tracks, sorted as the index sorts
 * them, by bytes, each once.
 */
export class TrackedIndex {
    readonly paths: readonly string[];

    constructor(paths: readonly string[]) {
        this.paths = paths;
    }

    /*
     * tracked_index.go: (*trackedIndex).tracks. It reports whether relativePath is tracked, or is a
     * directory holding a tracked path, which is what git's check-ignore asks of the index before any
     * pattern: a pathspec naming a directory matches every entry below it.
     */
    tracks(relativePath: string): boolean {
        if(relativePath === '') {
            return false;
        }
        const position = searchPaths(this.paths, relativePath, 0);
        if(position < this.paths.length && this.paths[position] === relativePath) {
            return true;
        }
        // The index sorts by bytes, so every path below a directory sits together, from the first at or
        // after "directory/". A sibling such as "directory.go" sorts before it and "directory0" after.
        const directoryPrefix = `${relativePath}/`;
        const below = searchPaths(this.paths, directoryPrefix, position);
        return below < this.paths.length && (this.paths[below] ?? '').startsWith(directoryPrefix);
    }
}

// slices.BinarySearch over paths from start: the first position at or after start whose path is not before
// target, in the index's order.
function searchPaths(paths: readonly string[], target: string, start: number): number {
    let low = start;
    let high = paths.length;
    while(low < high) {
        const middle = low + Math.floor((high - low) / 2);
        if(compareCodePoints(paths[middle] ?? panic('gitignore: a search past the paths'), target) < 0) {
            low = middle + 1;
        }
        else {
            high = middle;
        }
    }
    return low;
}

// What readRepositoryIndex read: the index, undefined when it fell back; the file it read or looked for;
// and why it fell back, '' when it read the index, where the Go's error is nil.
export interface IndexReadInterface {
    readonly index: TrackedIndex | undefined;
    readonly file: string;
    readonly fallback: string;
}

/*
 * tracked_index.go: gitDirectoryOf. It is the git directory of the repository whose `.git` is marker:
 * marker itself when it is a directory, and the directory its `gitdir:` line names, relative to marker's
 * own directory or absolute, when it is a file.
 */
export function gitDirectoryOf(marker: string, isDirectory: boolean): ResultType<string> {
    if(isDirectory) {
        return { kind: 'Ok', value: marker };
    }
    const contents = readTextFile(marker);
    if(contents.kind === 'Error') {
        return failure(`gitignore: reading ${marker}: ${contents.message}`);
    }
    const [named, found] = cutPrefix(trimSpace(contents.text), 'gitdir:');
    if(!found) {
        return failure(`gitignore: ${marker} is a file that names no git directory with a \`gitdir:\` line`);
    }
    let gitDirectory = trimSpace(named);
    if(!gitDirectory.startsWith('/')) {
        gitDirectory = join(dir(marker), gitDirectory);
    }
    return { kind: 'Ok', value: clean(gitDirectory) };
}

/*
 * tracked_index.go: commonDirectoryOf. It is the directory a git directory shares with its repository's
 * other worktrees, where the config and info/exclude live: the one its `commondir` file names, relative to
 * it or absolute, and the git directory itself when it has none, as a clone's and a submodule's have none.
 */
export function commonDirectoryOf(gitDirectory: string): string {
    const pointer = readTextFile(join(gitDirectory, 'commondir'));
    if(pointer.kind === 'Error') {
        return gitDirectory;
    }
    let commonDirectory = trimSpace(pointer.text);
    if(!commonDirectory.startsWith('/')) {
        commonDirectory = join(gitDirectory, commonDirectory);
    }
    return clean(commonDirectory);
}

/*
 * tracked_index.go: readRepositoryIndex. It reads the index of the repository whose `.git` is marker, and
 * names the file it read or looked for. Every failure is a reason to fall back to the ignore files alone,
 * and says which, as the Go's wraps one of the Err values.
 */
export function readRepositoryIndex(marker: string, isDirectory: boolean): IndexReadInterface {
    const gitDirectory = gitDirectoryOf(marker, isDirectory);
    if(gitDirectory.kind === 'Error') {
        return {
            index: undefined,
            file: join(marker, 'index'),
            fallback: `${noIndexText}: ${gitDirectory.error.message}`,
        };
    }
    const indexPath = join(gitDirectory.value, 'index');
    const hashSize = objectFormatOf(gitDirectory.value);
    if(hashSize.kind === 'Error') {
        return { index: undefined, file: indexPath, fallback: hashSize.error.message };
    }
    const contents = readBinaryFile(indexPath);
    if(contents.kind === 'Error') {
        if(contents.message.endsWith(': no such file')) {
            return {
                index: undefined,
                file: indexPath,
                fallback: `${noIndexText}: ${indexPath} does not exist, so nothing is tracked yet`,
            };
        }
        return {
            index: undefined,
            file: indexPath,
            fallback: `${noIndexText}: reading ${indexPath}: ${contents.message}`,
        };
    }
    const parsed = parseIndex(contents.bytes, hashSize.value);
    if(parsed.kind === 'Error') {
        return { index: undefined, file: indexPath, fallback: `gitignore: ${indexPath} ${parsed.error.message}` };
    }
    return { index: parsed.value, file: indexPath, fallback: '' };
}

/*
 * tracked_index.go: ObjectFormat. It is the object format of the repository whose git directory is
 * gitDirectory, as its index is read: the extensions.objectFormat its config sets, and "sha1" when the config
 * sets none or there is no config. The config is the common directory's, which a worktree's git directory
 * names in its `commondir` file. An error says the config couldn't be read, after noIndexText.
 */
function objectFormat(gitDirectory: string): ResultType<string> {
    const configurationPath = join(commonDirectoryOf(gitDirectory), 'config');
    const configuration = readTextFile(configurationPath);
    if(configuration.kind === 'Error') {
        if(configuration.message.endsWith(': no such file')) {
            return { kind: 'Ok', value: 'sha1' };
        }
        return failure(
            `${noIndexText}: reading ${configurationPath} for the repository's object format: ${configuration.message}`,
        );
    }
    const format = configurationObjectFormat(configuration.text);
    return { kind: 'Ok', value: format === '' ? 'sha1' : format };
}

// tracked_index.go: objectFormatOf. It is the size of the repository's object names, in bytes, which every
// index entry and the index's checksum are sized by, from its object format.
function objectFormatOf(gitDirectory: string): ResultType<number> {
    const format = objectFormat(gitDirectory);
    if(format.kind === 'Error') {
        return format;
    }
    switch(format.value) {
        case 'sha1':
            return { kind: 'Ok', value: 20 };
        case 'sha256':
            return { kind: 'Ok', value: 32 };
    }
    return failure(
        `${noIndexText}: ${join(commonDirectoryOf(gitDirectory), 'config')} names the object format ${quote(format.value)}, which git writes no index in`,
    );
}

/*
 * tracked_index.go: configurationObjectFormat. It is the value of extensions.objectFormat in a git config
 * file, '' when it sets none. Section and key names are case insensitive, as git reads them; a value may be
 * quoted, and a `#` or `;` outside quotes starts a comment. The Go reads the lines with a bufio.Scanner,
 * which drops each line's carriage return and stops at a line past 64 KiB; no config git writes holds one.
 */
function configurationObjectFormat(configuration: string): string {
    let inExtensions = false;
    let format = '';
    const lines = configuration.split('\n');
    for(let index = 0; index < lines.length; index++) {
        let line = trimSpace(lines[index] ?? panic('gitignore: a line index past the lines'));
        if(line.startsWith('[')) {
            const closing = line.indexOf(']');
            if(closing < 0) {
                inExtensions = false;
                continue;
            }
            inExtensions = equalFold(trimSpace(line.slice(1, closing)), 'extensions');
            // git reads a key on the same line as its section header.
            line = trimSpace(line.slice(closing + 1));
        }
        if(!inExtensions) {
            continue;
        }
        const assignment = line.indexOf('=');
        if(assignment < 0 || !equalFold(trimSpace(line.slice(0, assignment)), 'objectformat')) {
            continue;
        }
        // The last assignment wins, as in git.
        format = configurationValue(line.slice(assignment + 1));
    }
    return format;
}

// tracked_index.go: configurationValue, a config value with its comment, surrounding space and quotes
// removed.
function configurationValue(raw: string): string {
    let value = '';
    let quoted = false;
    for(let index = 0; index < raw.length; index++) {
        const character = raw[index] ?? panic('gitignore: a character index past the value');
        if(character === '"') {
            quoted = !quoted;
        }
        else if(!quoted && (character === '#' || character === ';')) {
            return trimSpace(value);
        }
        else {
            value += character;
        }
    }
    return trimSpace(value);
}

// byteAt is the byte at index of an index file, which every caller has checked is there, as the Go's
// slicing has.
function byteAt(bytes: Uint8Array, index: number): number {
    return bytes[index] ?? panic('gitignore: an index byte past the end of the file');
}

// binary.BigEndian.Uint16 at offset.
function uint16At(bytes: Uint8Array, offset: number): number {
    return byteAt(bytes, offset) * 0x100 + byteAt(bytes, offset + 1);
}

// binary.BigEndian.Uint32 at offset.
function uint32At(bytes: Uint8Array, offset: number): number {
    return byteAt(bytes, offset) * 0x1000000 + uint16At(bytes, offset + 1) * 0x100 + byteAt(bytes, offset + 3);
}

// opensWithSignature is whether an index file of at least four bytes opens with indexSignature.
function opensWithSignature(contents: Uint8Array): boolean {
    for(let index = 0; index < indexSignature.length; index++) {
        if(byteAt(contents, index) !== indexSignature[index]) {
            return false;
        }
    }
    return true;
}

// bytes.IndexByte of a NUL in bytes from start up to end, relative to start, or -1.
function nulFrom(bytes: Uint8Array, start: number, end: number): number {
    for(let index = start; index < end; index++) {
        if(byteAt(bytes, index) === 0) {
            return index - start;
        }
    }
    return -1;
}

// A parsed index, or why it can't be read, in the Go's words after the file's name: an Err value's text,
// and for a malformed index what is wrong with it.
type ParsedType =
    | { readonly kind: 'Ok'; readonly value: TrackedIndex }
    | { readonly kind: 'Error'; readonly error: { readonly message: string } };

function malformed(message: string): ParsedType {
    return { kind: 'Error', error: { message: `${malformedIndexText}: ${message}` } };
}

function refused(message: string): ParsedType {
    return { kind: 'Error', error: { message } };
}

/*
 * tracked_index.go: parseIndex. It reads an index of version 2, 3 or 4 whose object names are hashSize
 * bytes: every path it tracks, each once, sorted by bytes. Every entry is a tracked path whatever its flags
 * say: each stage of a conflict, a skip-worktree entry and an intent-to-add entry alike, as git's
 * check-ignore reads them.
 */
function parseIndex(contents: Uint8Array, hashSize: number): ParsedType {
    if(contents.length < 12 + hashSize || !opensWithSignature(contents)) {
        return malformed("it does not open with git's DIRC signature");
    }
    const version = uint32At(contents, 4);
    if(version < 2 || version > 4) {
        return malformed(`its version is ${version}, and git writes 2, 3 and 4`);
    }
    // body is the index without its checksum: everything the entries and extensions are read from ends here.
    const body = contents.length - hashSize;
    if(!checksumMatches(contents, body, hashSize)) {
        return malformed('its checksum does not match its contents, as a write cut short leaves it');
    }
    const entryCount = uint32At(contents, 8);

    const paths: string[] = [];
    let offset = 12;
    // previous is the last entry's path as its bytes, which version 4 rebuilds each path from.
    let previous: number[] = [];
    for(let entry = 0; entry < entryCount; entry++) {
        const flagsOffset = offset + indexEntryStatBytes + hashSize;
        if(flagsOffset + 2 > body) {
            return malformed(`entry ${entry + 1} runs past the end of its entries`);
        }
        const mode = uint32At(contents, offset + 24);
        if((mode & 0o170000) === indexModeDirectory) {
            return refused(sparseIndexText);
        }
        const flags = uint16At(contents, flagsOffset);
        let nameOffset = flagsOffset + 2;
        if((flags & indexFlagExtended) !== 0) {
            if(version < 3) {
                return malformed(`entry ${entry + 1} sets the extended flag, which version 2 has no room for`);
            }
            nameOffset += 2;
        }
        let name: number[] = [];
        if(version === 4) {
            const [removed, varintLength] = decodeIndexVarint(contents, Math.min(nameOffset, body), body);
            if(varintLength === 0 || removed > previous.length) {
                return malformed(`entry ${entry + 1} removes more of the previous path than it holds`);
            }
            const suffixOffset = nameOffset + varintLength;
            const terminator = nulFrom(contents, suffixOffset, body);
            if(terminator < 0) {
                return malformed(`entry ${entry + 1}'s path has no end`);
            }
            name = previous.slice(0, previous.length - removed);
            for(let index = suffixOffset; index < suffixOffset + terminator; index++) {
                name.push(byteAt(contents, index));
            }
            offset = suffixOffset + terminator + 1;
        }
        else {
            if(nameOffset > body) {
                return malformed(`entry ${entry + 1} runs past the end of its entries`);
            }
            const terminator = nulFrom(contents, nameOffset, body);
            if(terminator < 0) {
                return malformed(`entry ${entry + 1}'s path has no end`);
            }
            for(let index = nameOffset; index < nameOffset + terminator; index++) {
                name.push(byteAt(contents, index));
            }
            // Padded with one to eight NUL bytes to a multiple of eight from the entry's start.
            offset += (nameOffset - offset + terminator + 8) & ~7;
            if(offset > body) {
                return malformed(`entry ${entry + 1}'s padding runs past the end of its entries`);
            }
        }
        const text = decodeUtf8(name);
        const length = flags & indexFlagNameLength;
        if(length !== indexFlagNameLength && length !== name.length) {
            return malformed(`entry ${entry + 1}'s path, ${quote(text)}, is not the ${length} bytes its flags say`);
        }
        // A sparse directory entry is also a path ending in `/`, whatever an older writer put in its mode.
        if(text.endsWith('/')) {
            return refused(sparseIndexText);
        }
        // The stages of one conflicted path sit together; the path is tracked once.
        if(paths.length === 0 || paths[paths.length - 1] !== text) {
            paths.push(text);
        }
        previous = name;
    }
    const extensions = readIndexExtensions(contents, offset, body);
    if(extensions !== '') {
        return refused(extensions);
    }
    // git writes its entries sorted, and the lookups binary search them, so an index out of order is sorted
    // rather than misread.
    if(!isSorted(paths)) {
        paths.sort(compareCodePoints);
        return { kind: 'Ok', value: new TrackedIndex(compact(paths)) };
    }
    return { kind: 'Ok', value: new TrackedIndex(paths) };
}

// slices.IsSorted, in the index's order.
function isSorted(paths: readonly string[]): boolean {
    for(let index = 1; index < paths.length; index++) {
        if(compareCodePoints(paths[index] ?? '', paths[index - 1] ?? '') < 0) {
            return false;
        }
    }
    return true;
}

// slices.Compact: sorted paths with each run of one path kept once.
function compact(paths: readonly string[]): string[] {
    const kept: string[] = [];
    for(const path of paths) {
        if(kept.length === 0 || kept[kept.length - 1] !== path) {
            kept.push(path);
        }
    }
    return kept;
}

/*
 * tracked_index.go: verifyIndexChecksum. It holds the index to its trailing checksum, which git writes
 * over everything before it, the first body bytes. One that is all zeros is git's index.skipHash, which
 * writes none.
 */
function checksumMatches(contents: Uint8Array, body: number, hashSize: number): boolean {
    let written = false;
    for(let index = body; index < contents.length; index++) {
        if(byteAt(contents, index) !== 0) {
            written = true;
        }
    }
    if(!written) {
        return true;
    }
    const digest = hashSize === 32 ? sha256Sum(contents, body) : sha1Sum(contents, body);
    for(let index = 0; index < hashSize; index++) {
        if(byteAt(digest, index) !== byteAt(contents, body + index)) {
            return false;
        }
    }
    return true;
}

/*
 * tracked_index.go: readIndexExtensions. It walks the extensions after the entries, from start to end: a
 * four-byte signature, a 32-bit size, and that many bytes. One whose signature opens with a capital is
 * optional and skipped, as git skips it. Any other is required: `link` is a split index and `sdir` a sparse
 * one, and one git does not know it refuses, so it is refused here too. It is '' when every extension is one
 * to skip, and otherwise why the index can't be read, as parseIndex says it.
 */
function readIndexExtensions(contents: Uint8Array, start: number, end: number): string {
    let offset = start;
    while(offset < end) {
        const remaining = end - offset;
        if(remaining < 8) {
            return `${malformedIndexText}: ${remaining} bytes after its entries are too few for an extension`;
        }
        const signatureBytes = [
            byteAt(contents, offset),
            byteAt(contents, offset + 1),
            byteAt(contents, offset + 2),
            byteAt(contents, offset + 3),
        ];
        const signature = decodeUtf8(signatureBytes);
        const size = uint32At(contents, offset + 4);
        if(size > remaining - 8) {
            return `${malformedIndexText}: its ${quote(signature)} extension runs past the end`;
        }
        if(signature === 'link') {
            return splitIndexText;
        }
        if(signature === 'sdir') {
            return sparseIndexText;
        }
        const first = signatureBytes[0] ?? panic('gitignore: an extension with no signature');
        if(first < 0x41 || first > 0x5a) {
            return `${malformedIndexText}: it holds the required extension ${quote(signature)}, which git itself does not understand`;
        }
        offset += 8 + size;
    }
    return '';
}

/*
 * tracked_index.go: decodeIndexVarint. It reads version 4's prefix length from start, before end, in the
 * encoding of a pack's offset deltas: seven bits a byte, most significant first, each continuation adding
 * one before the shift. It returns the value and the bytes read, zero for an encoding that runs out or
 * overflows the Go's uint64.
 */
function decodeIndexVarint(contents: Uint8Array, start: number, end: number): readonly [number, number] {
    if(start >= end) {
        return [0, 0];
    }
    let character = byteAt(contents, start);
    let value = character & 0x7f;
    let read = 1;
    while((character & 0x80) !== 0) {
        if(start + read >= end || value + 1 > varintLimit) {
            return [0, 0];
        }
        value++;
        character = byteAt(contents, start + read);
        read++;
        value = value * 128 + (character & 0x7f);
    }
    return [value, read];
}

/*
 * gitignore.go: ExcludeFileOf, here beside the two functions it calls, which gitignore.ts can't import
 * from this file without the two importing each other. It is the exclude file git reads for the repository
 * whose `.git` is marker, an absolute path on the disk, and the name a Source gives it: ExcludeFile below a
 * `.git` directory, and below a `.git` file, `info/exclude` in the common directory of the git directory it
 * points to, which a worktree shares with its main checkout, named by its absolute path as git check-ignore
 * names it. A pointer that cannot be read gives ['', ''], since git cannot read that repository either.
 */
export function excludeFileOf(marker: string, isDirectory: boolean): readonly [string, string] {
    if(isDirectory) {
        return [join(dir(marker), ExcludeFile), ExcludeFile];
    }
    const gitDirectory = gitDirectoryOf(marker, false);
    if(gitDirectory.kind === 'Error') {
        return ['', ''];
    }
    const path = join(join(commonDirectoryOf(gitDirectory.value), 'info'), 'exclude');
    return [path, path];
}
