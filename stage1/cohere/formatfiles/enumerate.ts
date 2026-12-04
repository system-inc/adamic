/*
 * A port of cohere's internal/format/format_files/enumerate.go to Adamic 0.1: which files a tree offers
 * the formatter, the walk, its ignore layers, and an account of every file it did not offer. Each piece
 * names the Go it reads as.
 *
 * Where the port differs from the Go, and why:
 *
 *   - The format options. The Go's Enumerate starts by calling format_options.Resolve(root), which walks
 *     up from the root reading settings files as JSON, and 0.1 has no JSON. The port takes Resolve's
 *     answer as given (Resolution): the house ignore list and whether one was declared. The test's Go
 *     side calls Resolve on each tree and writes its answer into the cases, so the port is held to the
 *     Go's walk with the Go's own resolution. The ignorePatterns layer matches lint's globs
 *     (internal/lint/configuration), which this slice doesn't carry: a resolution whose settings name
 *     none is ported whole (the layer is there, and covers nothing), and one that names any is a panic,
 *     said out loud.
 *   - Git's ignore rules are the gitignore slice's port, reading a WorkingTree from disk (disk.ts).
 *   - The repository's index. Go's gitignore.New reads the index of a repository whose `.git` it finds,
 *     and a path the index tracks is never ignored; through a `.git` file it reads the index and
 *     info/exclude of the git directory the file names. The gitignore slice reads neither, since an index
 *     is git's binary format and 0.1 reads text. The port lists the index among the ignore files, as the
 *     Go does, and a repository whose index is there, or whose `.git` is a file, is a panic, said out
 *     loud. The cases hold neither (`GAPS.md`).
 *   - Go's filepath.Walk and filepath.WalkDir are written out here, as Go defines them, over fileStatus
 *     and readDirectory (walkTree and walkDirectories). Their callbacks' errors are the WalkStep union.
 *   - Go's maps (IgnoredByLayer, DeclinedExtensions) are Maps; their printing order is the driver's.
 */

import { panic, readDirectory } from 'adamic';
import { ExcludeFile, IgnoreFileName } from '../gitignore/gitignore.ts';
import { type Matcher, newMatcher } from '../gitignore/matcher.ts';
import { compilePatterns, type Patterns } from '../gitignore/patterns.ts';
import { base, clean, dir } from '../gitignore/path.ts';
import {
    DiskTree,
    lstat,
    statExists,
    statFindsNonDirectory,
    statIsDirectory,
    type LinkStatusInterface,
} from './disk.ts';
import { ext, goToLower, join, rel } from './golang.ts';

// format_options: what Resolve gives Enumerate. houseIgnore is the format block's `ignore` list, and
// houseIgnoreDeclared whether any tier declared one; source is the settings file that governs root, ''
// for none, and ignorePatterns its globs.
export interface ResolutionInterface {
    readonly houseIgnore: readonly string[];
    readonly houseIgnoreDeclared: boolean;
    readonly source: string;
    readonly ignorePatterns: readonly string[];
}

// format_options.ErrPrettierConfigRemains and NexusTierFileName, which the refusal of a .prettierignore
// names.
const errPrettierConfigRemains = 'Prettier config remains where cohere no longer reads it';
const nexusTierFileName = 'NexusCohere.jsonc';

// enumerate.go: the names the walk's layers are counted under. GitignoreLayer counts every git ignore
// source together.
export const GitignoreLayer = '.gitignore';
export const HouseIgnoreLayer = 'format.ignore';
export const IgnorePatternsLayer = 'ignorePatterns';
export const FixturesLayer = 'testdata';
export const VendoredLayer = 'Vendor';
export const GoVendoredLayer = 'vendor';

// enumerate.go: Enumeration, what a walk found, and why each file did not survive it. Every number is a
// subtraction someone can check: walked minus the ignore counts minus unhandled minus symbolicLinks is
// the number of files plus Adamic files held back.
export class Enumeration {
    readonly root: string;
    walked = 0;
    readonly ignoredByLayer = new Map<string, number>();
    unhandled = 0;
    symbolicLinks = 0;
    readonly nestedRepositories: string[] = [];
    readonly declinedExtensions = new Map<string, number>();
    readonly directories: string[] = [];
    readonly ignoreFiles: string[] = [];
    readonly files: string[] = [];
    readonly adamic: string[] = [];

    constructor(root: string) {
        this.root = root;
    }
}

// enumerate.go: NeverEntered, the directory names no walk of cohere's enters. A directory skipped
// here is counted under its own name, only when no ignore layer already named it.
export const NeverEntered = new Set<string>(['node_modules', '.build', '.cache', '.git', FixturesLayer]);

// What Enumerate gives: the enumeration, or the Go's error.
export type EnumeratedType =
    { readonly kind: 'Ok'; readonly enumeration: Enumeration } | { readonly kind: 'Error'; readonly message: string };

// enumerate.go: ignoreLayer, one of the project's ignore lists after git's. Only the house list is
// ported (above).
interface IgnoreLayerInterface {
    readonly name: string;
    readonly lines: Patterns;
}

// enumerate.go: (ignoreLayer).covers, whether the layer excludes a path relative to the walk root.
function covers(layer: IgnoreLayerInterface, relative: string, directory: boolean): boolean {
    return layer.lines.ignored(relative, directory)[0];
}

// What a walk's callback returns: go on, skip this directory (filepath.SkipDir), or stop with an error.
type WalkStepType =
    | { readonly kind: 'Continue' }
    | { readonly kind: 'SkipDirectory' }
    | { readonly kind: 'Error'; readonly message: string };

const proceed: WalkStepType = { kind: 'Continue' };
const skipDirectory: WalkStepType = { kind: 'SkipDirectory' };

// A walk's callback: the path, what Lstat said of it, and whether reading it failed (the Go's err).
type VisitType = (path: string, status: LinkStatusInterface, failed: boolean) => WalkStepType;

// path/filepath's walk: a directory is visited after it is read, with the error reading it, and then
// each of its entries in name order; SkipDir from a file skips the rest of its directory.
function walkTree(path: string, status: LinkStatusInterface, visit: VisitType): WalkStepType {
    if(!status.directory) {
        return visit(path, status, false);
    }
    const listing = readDirectory(path);
    const step = visit(path, status, listing.kind === 'Error');
    if(listing.kind === 'Error' || step.kind !== 'Continue') {
        return step;
    }
    for(const name of listing.names) {
        const child = join(path, name);
        const childStatus = lstat(child);
        if(!childStatus.exists) {
            const failed = visit(child, childStatus, true);
            if(failed.kind === 'Error') {
                return failed;
            }
            continue;
        }
        const walked = walkTree(child, childStatus, visit);
        if(walked.kind === 'Error' || (walked.kind === 'SkipDirectory' && !childStatus.directory)) {
            return walked;
        }
    }
    return proceed;
}

// filepath.Walk.
function walk(root: string, visit: VisitType): WalkStepType {
    const status = lstat(root);
    const step = status.exists ? walkTree(root, status, visit) : visit(root, status, true);
    return step.kind === 'SkipDirectory' ? proceed : step;
}

// path/filepath's walkDir: a directory is visited before it is read, and again with the error if
// reading it fails; SkipDir from a file skips the rest of its directory.
function walkDirectories(path: string, status: LinkStatusInterface, visit: VisitType): WalkStepType {
    const first = visit(path, status, false);
    if(first.kind !== 'Continue' || !status.directory) {
        return first.kind === 'SkipDirectory' && status.directory ? proceed : first;
    }
    const listing = readDirectory(path);
    if(listing.kind === 'Error') {
        const failed = visit(path, status, true);
        return failed.kind === 'SkipDirectory' ? proceed : failed;
    }
    for(const name of listing.names) {
        const child = join(path, name);
        const walked = walkDirectories(child, lstat(child), visit);
        if(walked.kind === 'SkipDirectory') {
            break;
        }
        if(walked.kind === 'Error') {
            return walked;
        }
    }
    return proceed;
}

// filepath.WalkDir.
function walkDir(root: string, visit: VisitType): WalkStepType {
    const status = lstat(root);
    const step = status.exists ? walkDirectories(root, status, visit) : visit(root, status, true);
    return step.kind === 'SkipDirectory' ? proceed : step;
}

// The names that make a directory a Go module's, or a Go workspace's.
const goModuleNames = ['go.mod', 'go.work'];

// enumerate.go: holdsGoModuleListed, read from the disk: whether directory holds a go.mod or a go.work that
// os.Stat finds as something other than a directory, which makes a vendor directory beside it the Go
// tool's copy of its dependencies.
function holdsGoModule(directory: string): boolean {
    for(const name of goModuleNames) {
        if(statFindsNonDirectory(join(directory, name))) {
            return true;
        }
    }
    return false;
}

// enumerate.go: parentOf, a slash path's directory, '' for an entry of the root, as the matchers key
// directories.
function parentOf(relative: string): string {
    const parent = dir(relative);
    return parent === '.' ? '' : parent;
}

// enumerate.go: HasOwnRepository reports whether a directory is the root of a git repository of its
// own: it holds a `.git`, a directory for a clone or a file for a submodule's gitlink.
export function hasOwnRepository(directory: string): boolean {
    return statExists(join(directory, '.git'));
}

// enumerate.go: repositoryBoundaryBetween reports whether a repository of its own begins at root or
// between root and the directory of the settings governing it.
export function repositoryBoundaryBetween(rootGiven: string, settingsDirectoryGiven: string): boolean {
    const root = clean(rootGiven);
    const settingsDirectory = clean(settingsDirectoryGiven);
    for(let directory = root; directory !== settingsDirectory; directory = dir(directory)) {
        if(hasOwnRepository(directory)) {
            return true;
        }
        if(dir(directory) === directory) {
            return false;
        }
    }
    return false;
}

// enumerate.go: NestedRepositoryContaining returns the outermost repository of its own that holds
// fileName below root, relative to root, or '' when the file belongs to root's repository or lies
// outside root.
export function nestedRepositoryContaining(rootGiven: string, fileName: string): string {
    const root = clean(rootGiven);
    let nested = '';
    for(let directory = dir(clean(fileName)); ; directory = dir(directory)) {
        const relative = rel(root, directory);
        if(relative === '' || relative === '.' || relative === '..' || relative.startsWith('../')) {
            return nested;
        }
        if(hasOwnRepository(directory)) {
            nested = relative;
        }
        if(dir(directory) === directory) {
            return nested;
        }
    }
}

// gitignore.go: RepositoryOf, the nearest directory at or above start holding a `.git` os.Lstat finds,
// a clone's directory or a worktree's or submodule's file, or '' when there is none: the repository whose
// ignore files govern start, as git finds it from a subdirectory.
function repositoryOf(start: string): string {
    for(let directory = clean(start); ; directory = dir(directory)) {
        if(lstat(join(directory, '.git')).exists) {
            return directory;
        }
        if(dir(directory) === directory) {
            return '';
        }
    }
}

// gitignore.go: (*Matcher).IndexFile, the index New reads or looks for: `.git/index` of a repository
// whose `.git` os.Stat finds as a directory, '' for one with no `.git`. What New reads past that is a
// panic, since the gitignore slice doesn't carry it: the paths an index tracks, and a `.git` file's git
// directory, whose index and info/exclude New reads (cohere 37c35a174 and 337697b3c).
function indexFileOf(repository: string): string {
    const marker = join(repository, '.git');
    if(!statExists(marker)) {
        return '';
    }
    if(!statIsDirectory(marker)) {
        panic(`${marker} is a .git file, whose git directory's index and info/exclude this port doesn't read`);
    }
    const index = join(marker, 'index');
    if(statExists(index)) {
        panic(`${index} is an index, whose tracked paths this port doesn't read`);
    }
    return index;
}

// The scope a path is asked through: the matcher of its directory, entered before it.
function scopeOf(scopes: ReadonlyMap<string, Matcher>, relative: string): Matcher {
    return scopes.get(parentOf(relative)) ?? panic(`no matcher for the directory of ${relative}`);
}

// enumerate.go: NestedRepositoriesBelow finds every repository of its own below root, the outermost of
// each, relative to root. It prunes only by git's ignore rules.
export function nestedRepositoriesBelow(
    root: string,
): { readonly kind: 'Ok'; readonly nested: readonly string[] } | { readonly kind: 'Error'; readonly message: string } {
    const disk = new DiskTree(root);
    disk.load(IgnoreFileName);
    disk.load('.git');
    disk.load(ExcludeFile);
    const matcher = newMatcher(disk.tree);
    if(matcher.kind === 'Error') {
        return { kind: 'Error', message: matcher.error.message };
    }
    // New reads the root's index, and a `.git` file's git directory, which indexFileOf refuses.
    indexFileOf(root);
    const scopes = new Map<string, Matcher>([['', matcher.value]]);
    const nested: string[] = [];
    const visit = function(path: string, status: LinkStatusInterface, failed: boolean): WalkStepType {
        if(failed || !status.directory) {
            return proceed;
        }
        const relative = rel(root, path);
        if(relative === '' || relative === '.') {
            return proceed;
        }
        if(base(path) === '.git') {
            return skipDirectory;
        }
        if(hasOwnRepository(path)) {
            nested.push(relative);
            return skipDirectory;
        }
        const scope = scopeOf(scopes, relative);
        if(scope.ignored(relative, true)[0]) {
            return skipDirectory;
        }
        disk.load(`${relative}/.git`);
        disk.load(`${relative}/${IgnoreFileName}`);
        const entered = scope.enter(relative);
        if(entered.kind === 'Error') {
            return { kind: 'Error', message: entered.error.message };
        }
        scopes.set(relative, entered.value);
        return proceed;
    };
    const walked = walkDir(root, visit);
    if(walked.kind === 'Error') {
        return { kind: 'Error', message: `walking ${root} for nested repositories: ${walked.message}` };
    }
    return { kind: 'Ok', nested };
}

// enumerate.go: Enumerate walks a project root and returns the files handles accepts. The layers, in
// order: git's ignore rules, read as git reads them; the house list, read with the same syntax; and the
// project's ignorePatterns (not ported, above). Each is counted separately, so a misconfigured layer
// shows as a suspicious zero rather than as a slightly smaller total.
export function enumerate(
    root: string,
    resolution: ResolutionInterface,
    handles: (fileName: string) => boolean,
): EnumeratedType {
    const enumeration = new Enumeration(root);

    const leftover = join(root, '.prettierignore');
    if(lstat(leftover).exists) {
        return {
            kind: 'Error',
            message: `${leftover}: ${errPrettierConfigRemains}; delete it, since the format block's "ignore" in the Nexus tier (${nexusTierFileName}) and the ignorePatterns of Cohere.jsonc say what the walk skips`,
        };
    }

    // cohere bcd625bce: the matcher is the repository's, entered into root, so at a project below its
    // repository's root the `.gitignore` files between the two and the repository's info/exclude decide
    // too, as they do for git check-ignore run there. A root in no repository is its own.
    const found = repositoryOf(root);
    const repository = found === '' ? root : found;
    const relativeRoot = rel(repository, root);
    const prefix = relativeRoot === '.' ? '' : relativeRoot;
    // inRepository is a path relative to root as the matcher keys it, relative to the repository.
    const inRepository = function(relative: string): string {
        if(relative === '.' || relative === '') {
            return prefix;
        }
        if(prefix === '') {
            return relative;
        }
        return `${prefix}/${relative}`;
    };
    const disk = new DiskTree(repository);
    disk.load(IgnoreFileName);
    disk.load('.git');
    disk.load(ExcludeFile);
    const repositoryMatcher = newMatcher(disk.tree);
    if(repositoryMatcher.kind === 'Error') {
        return { kind: 'Error', message: repositoryMatcher.error.message };
    }
    // Enter reads the `.git` and `.gitignore` of each directory it passes through, so they are loaded first.
    if(prefix !== '') {
        let between = '';
        for(const name of prefix.split('/')) {
            between = between === '' ? name : `${between}/${name}`;
            disk.load(`${between}/.git`);
            disk.load(`${between}/${IgnoreFileName}`);
        }
    }
    const matcher = repositoryMatcher.value.enter(prefix);
    if(matcher.kind === 'Error') {
        return { kind: 'Error', message: matcher.error.message };
    }
    // Every `.gitignore` from the walk's root up to the repository's: the matcher read each one on its way in.
    for(let directory = clean(root); ; directory = dir(directory)) {
        enumeration.ignoreFiles.push(join(directory, IgnoreFileName));
        if(directory === clean(repository) || dir(directory) === directory) {
            break;
        }
    }
    if(statIsDirectory(join(repository, '.git'))) {
        enumeration.ignoreFiles.push(clean(`${repository}/${ExcludeFile}`));
    }
    // cohere 37c35a174: the index, present or not, since a path it tracks is never ignored.
    const index = indexFileOf(repository);
    if(index !== '') {
        enumeration.ignoreFiles.push(index);
    }
    enumeration.ignoredByLayer.set(GitignoreLayer, 0);
    const layers: IgnoreLayerInterface[] = [];
    if(resolution.houseIgnoreDeclared) {
        const house = compilePatterns(resolution.houseIgnore, HouseIgnoreLayer);
        if(house.kind === 'Error') {
            return { kind: 'Error', message: house.error.message };
        }
        layers.push({ name: HouseIgnoreLayer, lines: house.value });
    }
    // The ignorePatterns layer, when settings govern root from inside its repository. With no globs it
    // covers nothing, so it is counted and never asked.
    if(resolution.source !== '' && !repositoryBoundaryBetween(root, dir(resolution.source))) {
        if(resolution.ignorePatterns.length > 0) {
            panic(`the ignorePatterns of ${resolution.source} are lint's globs, which this port doesn't carry`);
        }
        enumeration.ignoredByLayer.set(IgnorePatternsLayer, 0);
    }
    for(const layer of layers) {
        enumeration.ignoredByLayer.set(layer.name, 0);
    }
    const count = function(layer: string): void {
        enumeration.ignoredByLayer.set(layer, (enumeration.ignoredByLayer.get(layer) ?? 0) + 1);
    };

    // The matcher for each directory entered, by its path relative to root.
    const scopes = new Map<string, Matcher>([['', matcher.value]]);

    const visit = function(path: string, status: LinkStatusInterface, failed: boolean): WalkStepType {
        if(failed) {
            return proceed;
        }
        const relative = rel(root, path);
        if(relative === '') {
            return proceed;
        }
        if(status.directory) {
            // .git is never formatted and walking it is pure cost on a large repo.
            if(base(path) === '.git') {
                return skipDirectory;
            }
            // A directory with its own .git is somebody else's tree, and the ignore layers do not
            // exclude it.
            if(relative !== '.' && hasOwnRepository(path)) {
                enumeration.nestedRepositories.push(relative);
                return skipDirectory;
            }
            // enumerate.go: fixtures are never entered, before the ignore layers, and counted under testdata.
            if(base(path) === FixturesLayer) {
                count(FixturesLayer);
                return skipDirectory;
            }
            // Prune an ignored directory rather than descending and filtering its contents.
            if(relative === '.') {
                enumeration.directories.push(path);
                return proceed;
            }
            const scope = scopeOf(scopes, relative);
            if(scope.ignored(inRepository(relative), true)[0]) {
                count(GitignoreLayer);
                return skipDirectory;
            }
            for(const layer of layers) {
                if(covers(layer, relative, true)) {
                    count(layer.name);
                    return skipDirectory;
                }
            }
            // enumerate.go: what no ignore layer named and cohere never enters, before scope.Enter.
            if(NeverEntered.has(base(path))) {
                count(base(path));
                return skipDirectory;
            }
            // enumerate.go: Vendor at any depth holds someone else's code, counted under VendoredLayer.
            if(base(path) === VendoredLayer) {
                count(VendoredLayer);
                return skipDirectory;
            }
            // enumerate.go: a vendor directory beside a go.mod or a go.work is what `go mod vendor` or `go
            // work vendor` copied in, counted under GoVendoredLayer (cohere 76c33e857). One with no Go module
            // beside it is entered, since a JavaScript project may keep its own code in one.
            if(base(path) === GoVendoredLayer && holdsGoModule(dir(path))) {
                count(GoVendoredLayer);
                return skipDirectory;
            }
            disk.load(`${inRepository(relative)}/.git`);
            disk.load(`${inRepository(relative)}/${IgnoreFileName}`);
            const entered = scope.enter(inRepository(relative));
            if(entered.kind === 'Error') {
                return { kind: 'Error', message: entered.error.message };
            }
            scopes.set(relative, entered.value);
            enumeration.directories.push(path);
            enumeration.ignoreFiles.push(join(path, IgnoreFileName));
            return proceed;
        }

        // A symbolic link is never a directory to filepath.Walk, which does not follow it, so a link to a
        // directory arrives here as a file, and is skipped after the ignore layers have had their say.
        enumeration.walked++;

        const scope = scopeOf(scopes, relative);
        if(scope.ignored(inRepository(relative), false)[0]) {
            count(GitignoreLayer);
            return proceed;
        }
        for(const layer of layers) {
            if(covers(layer, relative, false)) {
                count(layer.name);
                return proceed;
            }
        }

        if(status.symbolicLink) {
            enumeration.symbolicLinks++;
            return proceed;
        }

        // cohere 483acc0e: .a files wait until a TypeScript program claims them.
        if(path.endsWith('.a') && base(path) !== '.a') {
            enumeration.adamic.push(path);
            return proceed;
        }

        if(!handles(path)) {
            enumeration.unhandled++;
            let extension = goToLower(ext(path));
            if(extension === '') {
                extension = '(none)';
            }
            enumeration.declinedExtensions.set(extension, (enumeration.declinedExtensions.get(extension) ?? 0) + 1);
            return proceed;
        }

        enumeration.files.push(path);
        return proceed;
    };
    const walked = walk(root, visit);
    if(walked.kind === 'Error') {
        return { kind: 'Error', message: `walking ${root}: ${walked.message}` };
    }

    return { kind: 'Ok', enumeration };
}
