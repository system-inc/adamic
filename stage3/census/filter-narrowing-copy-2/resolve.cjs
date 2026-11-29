'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const root = path.resolve(process.argv[2]);
const src = path.join(root, 'src');
const core = path.join(src, 'compiler/core.ts');
const roots = ts.sys.readDirectory(src, ['.ts'], []);
const program = ts.createProgram(roots, {
    target: ts.ScriptTarget.ESNext,
    module: ts.ModuleKind.NodeNext,
    moduleResolution: ts.ModuleResolutionKind.NodeNext,
    strict: true,
    skipLibCheck: true,
});
const checker = program.getTypeChecker();
const rows = [];
for (const source of program.getSourceFiles()) {
    if (!source.fileName.startsWith(src + path.sep)) continue;
    function visit(node) {
        if (ts.isCallExpression(node)) {
            const declaration = checker.getResolvedSignature(node)?.declaration;
            const name = declaration?.name?.text;
            if (declaration?.getSourceFile().fileName === core &&
                ['filter', 'filterNarrowed', 'filterNarrowedOptional'].includes(name)) {
                const owners = [];
                for (let parent = node.parent; parent; parent = parent.parent) {
                    if (ts.isFunctionLike(parent) && parent.name) owners.unshift(parent.name.getText(source));
                }
                const position = source.getLineAndCharacterOfPosition(node.getStart(source));
                rows.push({
                    file: path.relative(root, source.fileName),
                    line: position.line + 1,
                    column: position.character + 1,
                    owners,
                    name,
                    signature: declaration.getText(),
                    call: node.getText(source),
                });
            }
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
}
console.log(JSON.stringify({ roots: roots.length, rows }, null, 2));
