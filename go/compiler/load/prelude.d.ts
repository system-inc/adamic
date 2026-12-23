// The Adamic 0.1 prelude: what a program can use that es2024 does not declare.
// The full 0.1 library (Adamic.md) replaces es2024 with Adamic's own; until then, this.
// Its console is a file of its own, prelude_console.d.ts or Node's prelude_node.d.ts (source_fs.go).

// The host surface, one module a surface under the adamic: namespace, adamic:<folder>/.../<Module> (Adamic on
// #za5680j). Each is virtual: it has no file, so an import of it reads the declaration here and a host function
// lowers straight to its intrinsic. The 'adamic' barrel and the 'adamic/' modules are gone, with no alias, and
// Load refuses an import of one with its names' homes (retired_modules.go).

// Input, opened in 0.2 (Adamic.md). A failure is a value: 0.2 has no exceptions yet.
declare module 'adamic:file-system/File' {
    // One object, as nexus's File is. A call of a member on File, reached by its import, lowers to the
    // host intrinsic (lowering_host_file.go), so File and its members aren't values yet.
    export const File: {
        readonly readText: (
            path: string,
        ) =>
            | { readonly outcome: 'Success'; readonly text: string }
            | { readonly outcome: 'Failure'; readonly message: string };
        readonly readBytes: (
            path: string,
        ) =>
            | { readonly outcome: 'Success'; readonly bytes: Uint8Array }
            | { readonly outcome: 'Failure'; readonly message: string };
        readonly write: (
            path: string,
            text: string,
        ) => { readonly outcome: 'Success' } | { readonly outcome: 'Failure'; readonly message: string };
    };
    // The file system a walk needs: a directory's names in Node's order, and what a path names.
    export function readDirectory(
        path: string,
    ):
        | { readonly outcome: 'Success'; readonly names: readonly string[] }
        | { readonly outcome: 'Failure'; readonly message: string };
    export function fileStatus(path: string):
        | {
              readonly outcome: 'Success';
              readonly type: 'file' | 'directory' | 'other';
              readonly size: number;
              readonly symbolicLink: boolean;
          }
        | { readonly outcome: 'Failure'; readonly message: string };
}

declare module 'adamic:process/Arguments' {
    export function programArguments(): readonly string[];
}

declare module 'adamic:process/Panic' {
    export function panic(message: string): never;
}

declare module 'adamic:serialization/Json' {
    export function encodeJson<T>(value: T): string;
    export function decodeJson<T>(
        text: string,
    ): { readonly outcome: 'Success'; readonly value: T } | { readonly outcome: 'Failure'; readonly message: string };
}

declare module 'adamic:encoding/Utf8' {
    // A string's UTF-8, read in place: how many bytes it is, and the byte at an index, 0 to 255. A lone
    // surrogate is U+FFFD's bytes, as TextEncoder writes it. utf8At panics where the index isn't a byte.
    export function utf8ByteLength(text: string): number;
    export function utf8At(text: string, index: number): number;
}

declare module 'adamic:memory/Weak' {
    export interface WeakBrand {
        readonly adamicWeak?: never;
    }
    export type Weak<Target extends object> = (Target & WeakBrand) | undefined;
}

declare module 'adamic:concurrency/Parallel' {
    export function parallelMap<T, R>(items: readonly T[], work: (item: T, index: number) => R): R[];
}

declare module 'adamic:bridge/Tsgo' {
    // External checker library. Native build requires --tsgo <archive>; JavaScript is refused.
    // Paths and positions follow go/compiler/bridge/typescript_go/tsgo.h. Release each handle exactly once.
    export function tsgoProgram(tsconfig: string, files: readonly string[]): number;
    export function tsgoQuery(
        program: number,
        file: string,
        bytePosition: number,
    ): { readonly nodeKind: number; readonly symbolName: string; readonly type: string };
    // Constrained union parts, framed as documented in tsgo.h. Exact byte span and kind.
    export function tsgoTypeParts(
        program: number,
        file: string,
        byteStart: number,
        byteEnd: number,
        nodeKind: string,
    ): string;
    // Length-framed checker facts. Questions and schema: go/compiler/bridge/typescript_go/facts.md.
    export function tsgoInspect(
        program: number,
        file: string,
        byteStart: number,
        byteEnd: number,
        nodeKind: string,
        question: string,
    ): string;
    export function tsgoRelease(program: number): void;
}

// Adamic #bxaz0p1: text KV only; get preserves null, never undefined.
declare module 'adamic:workers/Kv' {
    export interface KvNamespace {
        get: (key: string) => Promise<string | null>;
        put: (key: string, value: string) => Promise<void>;
        delete: (key: string) => Promise<void>;
    }
}

declare module 'adamic:protocols/http/HttpServer' {
    export interface HttpField {
        readonly name: string;
        readonly value: string;
    }
    export interface HttpRequest {
        readonly method: string;
        readonly url: string;
        readonly path: string;
        readonly query: readonly HttpField[];
        readonly headers: readonly HttpField[];
        readonly body: string;
    }
    export interface HttpResponse {
        readonly status: number;
        readonly headers: readonly HttpField[];
        readonly body: string;
    }
}

// ES2025 Set operations. Stage 0 accepts concrete library Sets with matching representations.
interface Set<T> {
    union<U>(other: ReadonlySetLike<U>): Set<T | U>;
    intersection<U>(other: ReadonlySetLike<U>): Set<T & U>;
    difference<U>(other: ReadonlySetLike<U>): Set<T>;
    symmetricDifference<U>(other: ReadonlySetLike<U>): Set<T | U>;
    isSubsetOf<U>(other: ReadonlySetLike<U>): boolean;
    isSupersetOf<U>(other: ReadonlySetLike<U>): boolean;
    isDisjointFrom<U>(other: ReadonlySetLike<U>): boolean;
}
interface ReadonlySet<T> {
    union<U>(other: ReadonlySetLike<U>): Set<T | U>;
    intersection<U>(other: ReadonlySetLike<U>): Set<T & U>;
    difference<U>(other: ReadonlySetLike<U>): Set<T>;
    symmetricDifference<U>(other: ReadonlySetLike<U>): Set<T | U>;
    isSubsetOf<U>(other: ReadonlySetLike<U>): boolean;
    isSupersetOf<U>(other: ReadonlySetLike<U>): boolean;
    isDisjointFrom<U>(other: ReadonlySetLike<U>): boolean;
}

// Built-in collection iterators always provide done, including false on a yielded result.
// Requiring it here avoids an optional boolean slot while preserving the ECMAScript result union.
// The done arm is the library's IteratorReturnResult, so inferring T from Iterable<T> matches it to
// the iterator's return and takes the element alone; an anonymous arm adds its undefined to T.
type AdamicCollectionIteratorResultType<T> =
    { readonly done: false; readonly value: T } | IteratorReturnResult<undefined>;
interface MapIterator<T> {
    next(): AdamicCollectionIteratorResultType<T>;
}
interface SetIterator<T> {
    next(): AdamicCollectionIteratorResultType<T>;
}

interface ReadonlySetLike<T> {
    readonly size: number;
    readonly has: (value: T) => boolean;
    readonly keys: () => Iterator<T>;
}

// stringify can return undefined. The bundled TypeScript declaration's plain string result
// is not a proven type, so this overload keeps callers honest about the missing result.
interface JSON {
    stringify(value?: unknown, replacer?: unknown, space?: unknown): string | undefined;
}

// isArray proves an array, not its elements. The bundled any[] predicate would let a program read
// an unknown value as any typed array, so this overload narrows unknown to readonly unknown[], and a
// union member that is already an array keeps its own type.
interface ArrayConstructor {
    isArray(arg: unknown): arg is readonly unknown[];
}

// An argumentless new Map() takes its arguments from the slot it fills. The bundled any defaults
// would hand the program a Map<any, any> that relates to every map, so this overload infers K and V
// from the context, and an uncontextual new Map() is Map<unknown, unknown>.
interface MapConstructor {
    new <K = unknown, V = unknown>(): Map<K, V>;
}
