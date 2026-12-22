// From src/compiler/commandLineParser.ts:2317 (TypeScript 6.0.3, main adaptations).

interface OptionsNameMap {
    readonly size: number;
}
let watchOptionsNameMapCache: OptionsNameMap;
const optionsForWatch: readonly string[] = ['a', 'b'];
let creations = 0;
function createOptionNameMap(options: readonly string[]): OptionsNameMap {
    creations += 1;
    return { size: options.length };
}
function getWatchOptionsNameMap(): OptionsNameMap {
    return watchOptionsNameMapCache || (watchOptionsNameMapCache = createOptionNameMap(optionsForWatch));
}
console.log(`${getWatchOptionsNameMap().size}:${getWatchOptionsNameMap().size}:${creations}`);
