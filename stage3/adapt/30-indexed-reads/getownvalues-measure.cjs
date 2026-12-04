'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    ts = require('typescript'),
    crypto = require('node:crypto');
if(ts.version !== '6.0.3') throw Error('stock TypeScript 6.0.3 required');
const tree = path.resolve(process.argv[2]),
    mode = process.argv[3],
    label = process.argv[4],
    out = path.resolve(process.argv[5]);
const configName = path.join(tree, process.env.GETOWNVALUES_CONFIG || 'src/compiler/tsconfig.json'),
    read = ts.readConfigFile(configName, ts.sys.readFile);
const overrides =
    mode === 'adamic'
        ? {
              strict: true,
              erasableSyntaxOnly: false,
              noUncheckedIndexedAccess: true,
              exactOptionalPropertyTypes: true,
              verbatimModuleSyntax: true,
              allowImportingTsExtensions: true,
              noEmit: true,
              module: ts.ModuleKind.ESNext,
              moduleDetection: ts.ModuleDetectionKind.Force,
              moduleResolution: ts.ModuleResolutionKind.Bundler,
              target: ts.ScriptTarget.ES2024,
              lib: ['lib.es2024.d.ts'],
              types: [],
          }
        : {};
const config = ts.parseJsonConfigFileContent(read.config, ts.sys, path.dirname(configName), overrides, configName);
if(mode === 'adamic') config.options = overrides;
const name = path.join(tree, 'src/compiler/core.ts'),
    original = fs.readFileSync(name, 'utf8');
const sf = ts.createSourceFile(name, original, ts.ScriptTarget.Latest, true),
    owner = sf.statements.find((n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getOwnValues' && n.body),
    before = owner.getText(sf);
const spellings = {
    baseline: before,
    direct: before.replace('(collection as MapLike<T>)[key]', 'collection[key]'),
    'readonly-view': before.replace('collection as MapLike<T>', 'collection as Readonly<MapLike<T>> | readonly T[]'),
    'readonly-parameter': before
        .replace('collection: MapLike<T> | T[]', 'collection: Readonly<MapLike<T>> | readonly T[]')
        .replace('(collection as MapLike<T>)[key]', 'collection[key]'),
    'readonly-record': before
        .replace('collection: MapLike<T> | T[]', 'collection: Readonly<MapLike<T>>')
        .replace('(collection as MapLike<T>)[key]', 'collection[key]'),
    'record-parameter': before
        .replace('collection: MapLike<T> | T[]', 'collection: MapLike<T>')
        .replace('(collection as MapLike<T>)[key]', 'collection[key]'),
    'generic-collection': before
        .replace(
            'getOwnValues<T>(collection: MapLike<T> | T[])',
            'getOwnValues<T, C extends MapLike<T> | T[]>(collection: C)',
        )
        .replace('(collection as MapLike<T>)[key]', 'collection[key]'),
    keyof: before.replace('(collection as MapLike<T>)[key]', 'collection[key as keyof typeof collection]'),
};
if(!Object.hasOwn(spellings, label)) throw Error(label);
const text = original.slice(0, owner.getStart(sf)) + spellings[label] + original.slice(owner.end);
const host = ts.createCompilerHost(config.options, true),
    get = host.getSourceFile.bind(host);
host.getSourceFile = (file, lang, ...args) =>
    file === name ? ts.createSourceFile(file, text, lang, true) : get(file, lang, ...args);
const program = ts.createProgram(config.fileNames, config.options, host),
    checker = program.getTypeChecker(),
    file = program.getSourceFile(name);
const fn = file.statements.find((n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getOwnValues' && n.body);
const nodes = (root, p) => {
    let a = [];
    function visit(n) {
        if(p(n)) a.push(n);
        ts.forEachChild(n, visit);
    }
    visit(root);
    return a;
};
const show = (t) => (t ? checker.typeToString(t, undefined, ts.TypeFormatFlags.NoTruncation) : null);
const loc = (n) => {
    const f = n.getSourceFile(),
        p = f.getLineAndCharacterOfPosition(n.getStart(f));
    return path.relative(tree, f.fileName) + ':' + (p.line + 1) + ':' + (p.character + 1);
};
const describe = (n) => ({ text: n.getText(), type: show(checker.getTypeAtLocation(n)), where: loc(n) });
const access = nodes(fn, ts.isElementAccessExpression)[0];
const diagnostics = ts.getPreEmitDiagnostics(program).map((d) => ({
    code: d.code,
    where: d.file
        ? (() => {
              const p = d.file.getLineAndCharacterOfPosition(d.start);
              return path.relative(tree, d.file.fileName) + ':' + (p.line + 1) + ':' + (p.character + 1);
          })()
        : null,
    message: ts.flattenDiagnosticMessageText(d.messageText, '\n'),
}));
const callers = [];
for(const f of program.getSourceFiles()) {
    if(!f.fileName.startsWith(tree + '/src/')) continue;
    for(const n of nodes(f, (n) => ts.isCallExpression(n) && n.expression.getText(f) === 'getOwnValues'))
        callers.push({
            where: loc(n),
            text: n.getText(f),
            arguments: n.arguments.map(describe),
            signature: checker.signatureToString(
                checker.getResolvedSignature(n),
                undefined,
                ts.TypeFormatFlags.NoTruncation,
            ),
        });
}
const emit = (s, removeComments) =>
    ts.transpileModule(s, {
        compilerOptions: { module: ts.ModuleKind.ESNext, target: config.options.target, removeComments },
    }).outputText;
const hash = (s) => crypto.createHash('sha256').update(s).digest('hex');
const result = {
    typescript: ts.version,
    mode,
    label,
    coreSourceSha256: hash(original),
    candidateSourceSha256: hash(text),
    options: config.options,
    roots: config.fileNames.map((f) => path.relative(tree, f)),
    ownerBefore: before,
    ownerAfter: spellings[label],
    collection: describe(nodes(access, (n) => ts.isIdentifier(n) && n.text === 'collection')[0]),
    key: describe(nodes(access, (n) => ts.isIdentifier(n) && n.text === 'key')[0]),
    receiver: describe(access.expression),
    access: describe(access),
    argument: describe(ts.isNonNullExpression(access.parent) ? access.parent : access),
    casts: nodes(access, ts.isAsExpression).map((n) => ({
        source: describe(n.expression),
        target: describe(n),
        typescriptAssignable: checker.isTypeAssignableTo(
            checker.getTypeAtLocation(n.expression),
            checker.getTypeAtLocation(n),
        ),
    })),
    callers,
    diagnostics,
    javascript: [false, true].map((removeComments) => {
        const a = emit(original, removeComments),
            b = emit(text, removeComments);
        return {
            removeComments,
            identical: a === b,
            baselineHash: hash(a),
            candidateHash: hash(b),
            bytes: Buffer.byteLength(b),
        };
    }),
};
fs.writeFileSync(out, JSON.stringify(result, null, 2) + '\n');
if(process.argv[6]) fs.writeFileSync(process.argv[6], text);
