/*
 * Written by go/compiler/load/projects (go run ./go/compiler/load/projects) from Load's
 * corrections to TypeScript's bundled library, in go/compiler/load/regexp_library.go, and held to them by
 * TestTheRootProjectsAreLoadsOwn: change a correction there and run the generator, never edit this.
 *
 * Load's checker reads the corrected library in place of the published one. Each correction that widens what a
 * program may write is declared here as an overload of the member it corrects, under the name of the file it
 * corrects, so tsc in the projects accepts what Load's checker accepts: a later declaration's overloads are tried
 * first.
 */

// lib.es5.d.ts
interface String {
    replace(searchValue: string | RegExp, replacer: (substring: string, ...args: any[]) => unknown): string;
}

// lib.es2021.string.d.ts
interface String {
    replaceAll(searchValue: string | RegExp, replacer: (substring: string, ...args: any[]) => unknown): string;
}

// lib.es2015.symbol.wellknown.d.ts
interface RegExp {
    [Symbol.replace](string: string, replacer: (substring: string, ...args: any[]) => unknown): string;
}

// lib.es2015.symbol.wellknown.d.ts
interface String {
    replace(
        searchValue: {
            [Symbol.replace](string: string, replacer: (substring: string, ...args: any[]) => unknown): string;
        },
        replacer: (substring: string, ...args: any[]) => unknown,
    ): string;
}
