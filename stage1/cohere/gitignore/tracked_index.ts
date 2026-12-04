/*
 * A port of cohere's internal/gitignore/tracked_index.go to Adamic 0.1: the git directory a repository's
 * `.git` names, and the directory its worktrees share. gitignore.ts says what the port is and where it
 * differs from the Go.
 *
 * What is read here lies outside the working tree, in the git directory, so it is read from the disk with
 * 'adamic''s readTextFile, at the absolute paths the Go reads, and never from the WorkingTree's entries.
 * Each failure the Go reports with os's words is reported with 'adamic''s, which differ (`cannot read
 * <path>: no such file` where Go says `open <path>: no such file or directory`); no case reaches one, since
 * a failed read here is either a fallback the Go reads as absent or a `.git` file no test can make
 * unreadable while running as root.
 */

import { readTextFile } from 'adamic';
import { ExcludeFile, failure, type ResultType } from './gitignore.ts';
import { clean, dir, join } from './path.ts';
import { cutPrefix, trimSpace } from './strings.ts';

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
