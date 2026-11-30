'use strict';
// Seats, the self-accept tier's gates 2, 3 and 7 for a type-only adaptation (Adamic, Nov 29 on #bbssdcy), the per-tree
// half: run.sh calls it once on main's applied tree and once on the cut's, then once more to compare their hatch counts.
//   node gates.cjs scan TREE OUT FILE...     one applied tree: OUT/src-diagnostics.txt (every src project's files in
//                                            one program, stock TypeScript 6.0.3), OUT/transpile/FILE.js
//                                            (transpileModule), OUT/emit/FILE.js (the program's own emit of FILE), and
//                                            OUT/hatches/FILE.json (the hatch kinds counted by the AST)
//   node gates.cjs compare BASE_OUT HEAD_OUT FILE...   the hatch table, base against head; exit 1 when a kind goes up
//                                            or the head holds an `as` (or `<T>x`) the base doesn't, in order
// The hatch kinds are gate 7's (13:04:40Z: `as`, `!`, `any`, `@ts-` comments, `declare`, overloads) and its wider list
// (13:33:42Z: type predicates, `asserts` signatures, a property rewritten as a method, counted as method signatures).
// The counting follows the lane's tmp-audit/hatches.cjs (factory-writable-discriminant round 1), ported, with the
// three kinds added and angle-bracket assertions counted with `as`.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
const kinds = ['as', 'non_null', 'any', 'ts_comment', 'declare', 'overload', 'type_predicate', 'asserts', 'method_signature'];
const [mode, ...rest] = process.argv.slice(2);
if (mode === 'scan') scan(...rest);
else if (mode === 'compare') compare(...rest);
else throw new Error('usage: gates.cjs scan TREE OUT FILE... | compare BASE_OUT HEAD_OUT FILE...');

function write(file, text) {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, text);
}

function scan(treeArgument, outArgument, ...files) {
    assert.ok(treeArgument && outArgument && files.length, 'usage: gates.cjs scan TREE OUT FILE...');
    const tree = fs.realpathSync(treeArgument);
    const out = path.resolve(outArgument);
    const strip = text => text.split(tree + path.sep).join('').split(tree).join('<tree>');
    const host = {
        ...ts.sys,
        onUnRecoverableConfigFileDiagnostic: diagnostic => {
            throw new Error(ts.flattenDiagnosticMessageText(diagnostic.messageText, '\n'));
        },
    };
    const parse = project => {
        const config = ts.getParsedCommandLineOfConfigFile(project, {}, host);
        assert.ok(config, project);
        return config;
    };

    // The compiler project's options, as tsc -p src/compiler reads them, made one emitting program over every src
    // project's files: project references, composite builds, rootDir and declaration output are dropped, so every
    // import resolves to its .ts source and no project needs another's built output.
    const compiler = parse(path.join(tree, 'src/compiler/tsconfig.json'));
    const projects = fs.readdirSync(path.join(tree, 'src'), { withFileTypes: true })
        .filter(entry => entry.isDirectory() && fs.existsSync(path.join(tree, 'src', entry.name, 'tsconfig.json')))
        .map(entry => entry.name).sort();
    const roots = new Set();
    for (const project of projects) {
        for (const file of parse(path.join(tree, 'src', project, 'tsconfig.json')).fileNames) roots.add(path.resolve(file));
    }
    for (const file of files) assert.ok(roots.has(path.join(tree, file)), `${file} is in no src project`);
    const options = { ...compiler.options };
    for (const key of ['composite', 'incremental', 'tsBuildInfoFile', 'rootDir', 'rootDirs', 'declaration', 'declarationMap',
        'emitDeclarationOnly', 'sourceMap', 'inlineSourceMap', 'inlineSources', 'noEmit', 'noEmitOnError', 'outFile', 'build']) {
        delete options[key];
    }
    options.outDir = path.join(out, 'emit-root');
    options.noEmitOnError = false;
    const program = ts.createProgram({ rootNames: [...roots].sort(), options });
    const diagnostics = ts.getPreEmitDiagnostics(program).map(diagnostic => {
        const text = strip(ts.flattenDiagnosticMessageText(diagnostic.messageText, ' '));
        if (!diagnostic.file) return `TS${diagnostic.code}: ${text}`;
        // The line, not the column: an inserted modifier moves the columns after it on its own line.
        const { line } = diagnostic.file.getLineAndCharacterOfPosition(diagnostic.start ?? 0);
        return `${strip(diagnostic.file.fileName)}(${line + 1}): TS${diagnostic.code}: ${text}`;
    }).sort();
    write(path.join(out, 'src-diagnostics.txt'), diagnostics.map(line => line + '\n').join(''));
    console.log(`projects=${projects.join(',')} roots=${roots.size} src_diagnostics=${diagnostics.length}`);

    const transpileOptions = { ...compiler.options, sourceMap: false, inlineSourceMap: false, declaration: false,
        declarationMap: false, emitDeclarationOnly: false, noEmit: false };
    for (const file of files) {
        const text = fs.readFileSync(path.join(tree, file), 'utf8');
        const result = ts.transpileModule(text, { fileName: file, compilerOptions: transpileOptions });
        assert.ok(result.outputText.length, `no JavaScript from transpileModule for ${file}`);
        write(path.join(out, 'transpile', file.replace(/\.ts$/, '.js')), result.outputText);

        const source = program.getSourceFile(path.join(tree, file));
        assert.ok(source, `${file} isn't in the program`);
        const emitted = [];
        const result2 = program.emit(source, (name, data) => {
            if (name.endsWith('.js')) emitted.push(data);
        });
        assert.equal(result2.emitSkipped, false, `program emit skipped ${file}`);
        assert.equal(emitted.length, 1, `program emit of ${file} wrote ${emitted.length} JavaScript files`);
        write(path.join(out, 'emit', file.replace(/\.ts$/, '.js')), emitted[0]);

        write(path.join(out, 'hatches', file + '.json'), JSON.stringify(hatches(text, file)) + '\n');
    }
}

function hatches(text, file) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    const counts = Object.fromEntries(kinds.map(kind => [kind, 0]));
    const casts = [];
    const comments = new Set();
    const collect = ranges => {
        for (const range of ranges ?? []) {
            if (text.slice(range.pos, range.end).includes('@ts-')) comments.add(range.pos);
        }
    };
    function visit(node) {
        collect(ts.getLeadingCommentRanges(text, node.getFullStart()));
        collect(ts.getTrailingCommentRanges(text, node.end));
        if (ts.isAsExpression(node) || ts.isTypeAssertionExpression(node)) {
            counts.as++;
            casts.push(node.getText(source));
        }
        if (ts.isNonNullExpression(node)) counts.non_null++;
        if (node.kind === ts.SyntaxKind.AnyKeyword) counts.any++;
        if (node.kind === ts.SyntaxKind.DeclareKeyword) counts.declare++;
        if ((ts.isFunctionDeclaration(node) || ts.isMethodDeclaration(node) || ts.isConstructorDeclaration(node)) && !node.body) {
            counts.overload++;
        }
        if (ts.isInterfaceDeclaration(node) || ts.isTypeLiteralNode(node)) {
            const groups = new Map();
            for (const member of node.members) {
                let name;
                if (ts.isMethodSignature(member)) name = 'method ' + member.name.getText(source);
                if (ts.isCallSignatureDeclaration(member)) name = 'call';
                if (ts.isConstructSignatureDeclaration(member)) name = 'construct';
                if (name !== undefined) groups.set(name, (groups.get(name) ?? 0) + 1);
            }
            for (const size of groups.values()) if (size > 1) counts.overload += size;
        }
        if (ts.isTypePredicateNode(node)) {
            if (node.assertsModifier) counts.asserts++;
            else counts.type_predicate++;
        }
        if (ts.isMethodSignature(node)) counts.method_signature++;
        ts.forEachChild(node, visit);
    }
    visit(source);
    counts.ts_comment = comments.size;
    return { counts, casts };
}

function compare(baseOut, headOut, ...files) {
    assert.ok(baseOut && headOut && files.length, 'usage: gates.cjs compare BASE_OUT HEAD_OUT FILE...');
    let failed = false;
    console.log(['file', 'kind', 'base', 'head', 'increase'].join('\t'));
    for (const file of files) {
        const read = out => JSON.parse(fs.readFileSync(path.join(out, 'hatches', file + '.json'), 'utf8'));
        const before = read(baseOut);
        const after = read(headOut);
        for (const kind of kinds) {
            const increase = after.counts[kind] - before.counts[kind];
            if (increase > 0) failed = true;
            console.log([file, kind, before.counts[kind], after.counts[kind], increase].join('\t'));
        }
        // Every head assertion matches a base one, expression and target, in source order; removals are fine.
        let offset = 0;
        for (const cast of after.casts) {
            const found = before.casts.indexOf(cast, offset);
            if (found < 0) {
                failed = true;
                console.log(`${file}\tnew or changed assertion\t${cast.slice(0, 200)}`);
                break;
            }
            offset = found + 1;
        }
        console.log(`${file}\tassertions matched\t${before.casts.length}\t${after.casts.length}`);
    }
    process.exitCode = Number(failed);
}
