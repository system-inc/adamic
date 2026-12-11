const fs = require('fs'),
    path = require('path');
const { spawnSync } = require('node:child_process');
const { nodeFor } = require('../../../../internal/host_configuration/configuration.cjs');
// Stock compiler comparison with the selected loader's checker options.
const repo = path.resolve(process.argv[2]);
const logs = path.resolve(process.argv[3]);
fs.mkdirSync(logs, { recursive: true });
const bucket = __dirname;
// An explicit gate API uses the same bundled Node declarations the loader serves.
// Preserve the installed adamic/language API path for the standalone adaptation proof.
const nodeModules = fs.realpathSync(
    repo +
        (process.env.CENSUS_TYPESCRIPT
            ? '/go/compiler/load/node_types/node_modules'
            : '/adamic/language/api/node_modules'),
);
const ts = require(process.env.CENSUS_TYPESCRIPT || nodeModules + '/typescript');
if(ts.version !== '6.0.3' || require(nodeModules + '/@types/node/package.json').version !== '25.3.3')
    throw Error('pin');
const options = {
    strict: true,
    noUncheckedIndexedAccess: true,
    exactOptionalPropertyTypes: true,
    erasableSyntaxOnly: false,
    verbatimModuleSyntax: true,
    allowImportingTsExtensions: true,
    noEmit: true,
    module: ts.ModuleKind.ESNext,
    moduleDetection: ts.ModuleDetectionKind.Force,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    target: ts.ScriptTarget.ES2024,
    lib: ['lib.es2024.d.ts'],
    types: [],
};
// The loader's Node view of the prelude, as go/compiler/load/source_file_system.go serves it: prelude.d.ts, which declares
// no console, and prelude_node.d.ts in the standalone console's place, Node's console and NodeJS.Process's
// recordreplay.
const prelude = fs.readFileSync(repo + '/go/compiler/load/prelude.d.ts', 'utf8');
const nodePrelude = fs.readFileSync(repo + '/go/compiler/load/prelude_node.d.ts', 'utf8');
function declarations(name, text) {
    const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
    const consoles = [],
        processes = [];
    function visit(node) {
        if(ts.isVariableStatement(node)) {
            for(const declaration of node.declarationList.declarations) {
                if(!ts.isIdentifier(declaration.name)) continue;
                if(declaration.name.text === 'console') consoles.push(node);
                if(declaration.name.text === 'process') processes.push(node);
            }
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    return { consoles: consoles.length, processes: processes.length };
}
const sharedDeclarations = declarations('prelude.d.ts', prelude),
    nodeDeclarations = declarations('prelude_node.d.ts', nodePrelude);
if(sharedDeclarations.consoles !== 0 || nodeDeclarations.consoles !== 1)
    throw Error(
        `Stock prelude check: expected prelude.d.ts to declare no console and prelude_node.d.ts exactly one, found ${sharedDeclarations.consoles} and ${nodeDeclarations.consoles}`,
    );
if(sharedDeclarations.processes !== 0 || nodeDeclarations.processes !== 0)
    throw Error(
        "Stock prelude check: found a process declaration; the stock check would otherwise type-check against the prelude's process instead of Node's",
    );
const mutant = process.argv.includes('--mutant');
const all = [];
for(const [index, row] of JSON.parse(fs.readFileSync(bucket + '/status.json')).entries()) {
    if(process.env.ADAMIC_HOST_STOCK_ROW && process.env.ADAMIC_HOST_STOCK_ROW !== row.file) continue;
    if(mutant && row.file !== '23_newLine.a') continue;
    const nodeBinary = nodeFor(row, index + 1);
    // This is a checker, not the fixture's Node oracle: stage0 still runs here
    // when the reference build is absent.
    if(nodeBinary && row.configuration && process.env.ADAMIC_HOST_STOCK_ROW !== row.file) {
        const result = spawnSync(nodeBinary, [__filename, repo, logs, ...(mutant ? ['--mutant'] : [])], {
            env: { ...process.env, ADAMIC_HOST_STOCK_ROW: row.file },
            encoding: 'utf8',
        });
        if(result.error) throw result.error;
        if(result.status !== 0) throw Error(result.stdout + result.stderr);
        const recorded = JSON.parse(fs.readFileSync(logs + '/' + (mutant ? 'stock-mutant' : 'stock') + '.json'));
        all.push(...recorded.results);
        continue;
    }
    const real = bucket + '/' + row.file,
        alias = real + '.ts',
        pp = '/adamic-prelude/adamic.d.ts',
        np = '/adamic-prelude/node.d.ts';
    const host = ts.createCompilerHost(options),
        read = host.readFile.bind(host),
        exists = host.fileExists.bind(host);
    host.fileExists = (f) => f === alias || f === pp || f === np || exists(f);
    host.readFile = (f) =>
        f === alias
            ? fs.readFileSync(real, 'utf8') + (mutant ? '\nconst rerecordMutant: number = _os.EOL;\n' : '')
            : f === pp
              ? prelude
              : f === np
                ? nodePrelude
                : read(f);
    host.getSourceFile = (f, language) => {
        const s = host.readFile(f);
        return s === undefined ? undefined : ts.createSourceFile(f, s, language, true);
    };
    const program = ts.createProgram([alias, np, pp, nodeModules + '/@types/node/index.d.ts'], options, host);
    const syntax = program.getSyntacticDiagnostics();
    const ds = syntax.length ? syntax : ts.getPreEmitDiagnostics(program);
    function format(d) {
        const pos = d.file ? d.file.getLineAndCharacterOfPosition(d.start) : null;
        const name = d.file
            ? d.file.fileName
                  .replace(alias, real)
                  .replace(bucket + '/', 'go/tests/typescript/fixtures/host/')
                  .replace(repo + '/', '')
            : null;
        return (
            (name ? `${name}:${pos.line + 1}:${pos.character + 1}: ` : '') +
            `error TS${d.code}: ` +
            ts.flattenDiagnosticMessageText(d.messageText, '\n')
        );
    }
    const diagnostics = ds.map((d) => ({
        code: d.code,
        file: d.file?.fileName
            .replace(alias, real)
            .replace(bucket + '/', 'go/tests/typescript/fixtures/host/')
            .replace(repo + '/', ''),
        start: d.start,
        text: format(d),
    }));
    fs.writeFileSync(
        logs + '/' + row.file + (mutant ? '.mutant' : '') + '.tsc.log',
        diagnostics
            .map((d) => d.text)
            .sort()
            .join('\n') + (ds.length ? '\n' : ''),
    );
    all.push({
        file: row.file,
        exit: ds.length ? 1 : 0,
        diagnostics,
        ...(!nodeBinary ? { nodeReferenceSkipped: true } : {}),
    });
}
fs.writeFileSync(
    logs + '/' + (mutant ? 'stock-mutant' : 'stock') + '.json',
    JSON.stringify({ version: ts.version, options, results: all }, null, 2) + '\n',
);
console.log(
    all
        .map((x) =>
            x.skipped
                ? `${x.file}: skipped configuration ${x.configuration.name}`
                : `${x.file}: stock diagnostics=${x.diagnostics.length}`,
        )
        .join('\n'),
);

if(mutant) {
    if(all.length !== 1 || !all[0].diagnostics.some((d) => d.code === 2322))
        throw Error('SURVIVING stock checker mutant');
    console.log('caught stock checker mutant: TS2322 for _os.EOL assigned to number');
}
else {
    const status = JSON.parse(fs.readFileSync(bucket + '/status.json'));
    for(const result of all) {
        const row = status.find((r) => r.file === result.file);
        const expected = row.stage0.outcome === 'Checker' ? row.stage0.what : '';
        const actual = result.diagnostics.map((d) => d.text).join('\n');
        if(actual !== expected) throw Error('Stock comparison differs: ' + result.file + '\n' + actual);
    }
    const skipped = all.filter((result) => result.nodeReferenceSkipped).length;
    console.log(
        skipped
            ? `pass: stock checker agrees with every classified row; ${skipped} reference builds unavailable`
            : 'pass: stock checker agrees with every classified row',
    );
}
