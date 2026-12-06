'use strict';
const fs = require('fs'),
    path = require('path'),
    assert = require('assert/strict'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript');
const s = '/workspace/scratch/core-finish',
    side = process.argv[2],
    tree = s + '/' + side;
assert.equal(ts.version, '6.0.3');
const files = ts.sys
    .readDirectory(
        tree + '/src',
        ['.ts', '.tsx', '.js', '.jsx', '.mts', '.cts', '.mjs', '.cjs'],
        ['**/node_modules/**'],
    )
    .sort();
const options = {
    target: ts.ScriptTarget.ES2024,
    module: ts.ModuleKind.NodeNext,
    moduleResolution: ts.ModuleResolutionKind.NodeNext,
    jsx: ts.JsxEmit.Preserve,
    allowJs: true,
    skipLibCheck: true,
    noEmit: true,
    typeRoots: ['/workspace/adamic/stage3/typescript/node_modules/@types'],
};
const host = {
    getScriptFileNames: () => files,
    getScriptVersion: () => '0',
    getScriptSnapshot: (f) => (ts.sys.fileExists(f) ? ts.ScriptSnapshot.fromString(ts.sys.readFile(f)) : undefined),
    getCurrentDirectory: () => tree,
    getCompilationSettings: () => options,
    getDefaultLibFileName: (o) => ts.getDefaultLibFilePath(o),
    fileExists: ts.sys.fileExists,
    readFile: ts.sys.readFile,
    readDirectory: ts.sys.readDirectory,
    directoryExists: ts.sys.directoryExists,
    getDirectories: ts.sys.getDirectories,
    useCaseSensitiveFileNames: () => true,
};
const service = ts.createLanguageService(host, ts.createDocumentRegistry()),
    program = service.getProgram();
let definitions = [];
for(const sf of program.getSourceFiles().filter((f) => f.fileName.startsWith(tree + '/src/'))) {
    function visit(n) {
        if(ts.isFunctionDeclaration(n) && n.name?.text === 'getFunctionName' && n.body)
            definitions.push({ sf, node: n });
        ts.forEachChild(n, visit);
    }
    visit(sf);
}
assert.equal(definitions.length, 1);
const { sf, node } = definitions[0],
    groups = service.findReferences(sf.fileName, node.name.getStart(sf));
assert(groups?.length);
const refs = [];
function owner(source, pos) {
    let found = source;
    function visit(n) {
        if(n.getStart(source) <= pos && pos < n.end) {
            found = n;
            ts.forEachChild(n, visit);
        }
    }
    visit(source);
    for(let p = found; p; p = p.parent) if(ts.isFunctionLike(p)) return p.name?.getText(source) || '<callback>';
    return '<module>';
}
for(const g of groups)
    for(const r of g.references) {
        const source = program.getSourceFile(r.fileName),
            lc = source.getLineAndCharacterOfPosition(r.textSpan.start);
        refs.push({
            file: path.relative(tree, r.fileName),
            line: lc.line + 1,
            column: lc.character + 1,
            enclosingFunction: owner(source, r.textSpan.start),
            definition: r.textSpan.start === node.name.getStart(sf) && r.fileName === sf.fileName,
            lineText: source.text.split(/\r?\n/)[lc.line],
        });
    }
assert.equal(refs.length, 2);
if(side === 'head2') {
    assert.equal(path.relative(tree, sf.fileName), 'src/deprecatedCompat/deprecate.ts');
    assert(refs.every((r) => r.file === 'src/deprecatedCompat/deprecate.ts'));
    assert.equal(node.modifiers?.length || 0, 0);
}
const compilerFiles = ts.sys.readDirectory(tree + '/src/compiler', ['.ts'], ['**/node_modules/**']).sort();
assert.equal(compilerFiles.length, 79);
const compilerProgram = ts.createProgram(compilerFiles, options);
const deprecated = compilerProgram
    .getSourceFiles()
    .filter((f) => f.fileName.includes('/src/deprecatedCompat/'))
    .map((f) => path.relative(tree, f.fileName));
assert.equal(deprecated.length, 0, 'compiler roots import deprecatedCompat');
fs.writeFileSync(
    s + '/raw/' + side + '-stock-references.json',
    JSON.stringify(
        {
            typescript: ts.version,
            method: 'stock languageService.findReferences',
            rootCount: files.length,
            definitionFile: path.relative(tree, sf.fileName),
            references: refs,
            compilerRoots: 79,
            compilerLoadedFiles: compilerProgram.getSourceFiles().map((f) => f.fileName),
            deprecatedCompatImported: deprecated,
        },
        null,
        2,
    ) + '\n',
);
service.dispose();
console.log('stock references', JSON.stringify(refs), 'compiler deprecatedCompat files', deprecated.length);
