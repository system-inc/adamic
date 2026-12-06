'use strict';
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const ts = require('typescript');
const { compiler, nodes } = require('../47-host-errors/adapt.cjs');
const manifest = require('./proofs/targets.json');
const recordreplay = require('./recordreplay.cjs');
const local = '_crypto';
const watchDirectorySpec = require('./proofs/watch-directory.json');
function watchDirectoryProperty(file) {
    const owner = one(
        nodes(ts, file, (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getNodeSystem'),
        'getNodeSystem',
    );
    const declaration = one(
        nodes(ts, owner, (n) => ts.isVariableDeclaration(n) && n.name.getText(file) === 'nodeSystem'),
        'nodeSystem declaration',
    );
    assert(ts.isObjectLiteralExpression(declaration.initializer), 'nodeSystem must be an object literal');
    return one(
        declaration.initializer.properties.filter((n) => n.name?.getText(file) === 'watchDirectory'),
        'nodeSystem watchDirectory',
    );
}
function validateWatchDirectory(text) {
    const file = ts.createSourceFile('sys.ts', text, ts.ScriptTarget.Latest, true);
    const property = watchDirectoryProperty(file);
    assert.equal(property.getText(file), watchDirectorySpec.after, 'watchDirectory forwarder drift');
    assert(ts.isPropertyAssignment(property) && ts.isArrowFunction(property.initializer));
    const arrow = property.initializer;
    const system = one(
        file.statements.filter((n) => ts.isInterfaceDeclaration(n) && n.name.text === 'System'),
        'System interface',
    );
    const slot = one(
        system.members.filter((n) => n.name?.getText(file) === 'watchDirectory'),
        'System.watchDirectory',
    );
    const parameters = (node) =>
        node.parameters.map((p) => {
            assert(!p.dotDotDotToken && !p.initializer, 'no rest or default parameters');
            return [p.name.getText(file), p.type?.getText(file), !!p.questionToken];
        });
    assert.deepEqual(parameters(arrow), parameters(slot), 'forwarder must exactly match System.watchDirectory');
    assert(ts.isCallExpression(arrow.body) && arrow.body.expression.getText(file) === 'watchDirectory');
    assert.deepEqual(
        arrow.body.arguments.map((n) => n.getText(file)),
        ['path', 'callback', '!!recursive', 'options'],
    );
    return property;
}
function forwardWatchDirectory(text) {
    const file = ts.createSourceFile('sys.ts', text, ts.ScriptTarget.Latest, true);
    const property = watchDirectoryProperty(file);
    assert(
        ts.isShorthandPropertyAssignment(property) && property.getText(file) === watchDirectorySpec.before,
        'watchDirectory shorthand drift',
    );
    const after = text.slice(0, property.getStart(file)) + watchDirectorySpec.after + text.slice(property.end);
    validateWatchDirectory(after);
    return after;
}

const resolveHost = require('./proofs/resolve-host.json');
function forwardResolveHost(text) {
    for(const [before, after] of [
        [resolveHost.before, resolveHost.after],
        [resolveHost.annotationBefore, resolveHost.annotationAfter],
    ]) {
        assert.equal(text.split(before).length, 2, 'resolve host missing or duplicate site');
        text = text.replace(before, after.replace(/\n/g, text.includes('\r\n') ? '\r\n' : '\n'));
    }
    return text;
}
const requireBefore = 'require: (baseDir, moduleName) => {';
const requireAfter = 'require: (baseDir, moduleName): ModuleImportResult => {';
const ownerText = (text) => text.replace(/\r?\n/g, '\r\n');
function annotateRequire(text) {
    assert.equal(text.split(requireBefore).length, 2, 'require result: missing or duplicate arrow');
    const after = text.replace(requireBefore, requireAfter);
    for(const removeComments of [false, true]) {
        const emit = (source) =>
            ts.transpileModule(source, {
                compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext, removeComments },
            }).outputText;
        assert.equal(emit(after), emit(text), 'require result annotation changed JavaScript');
    }
    return after;
}
const importText = 'import * as _crypto from "node:crypto";';
const declarationText = 'let _crypto: typeof import("crypto") | undefined;';
const blockLines = [
    '        // crypto can be absent on reduced node installations',
    '        ' + declarationText,
    '        try {',
    '            _crypto = require("crypto");',
    '        }',
    '        catch {',
    '            _crypto = undefined;',
    '        }',
];
function hash(text) {
    return crypto.createHash('sha256').update(text).digest('hex');
}
function one(found, label) {
    assert.equal(found.length, 1, `${label}: want one, got ${found.length}`);
    return found[0];
}
function validateBindings(program, file, done) {
    const checker = program.getTypeChecker();
    const nodeSystem = one(
        nodes(ts, file, (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getNodeSystem'),
        'getNodeSystem',
    );
    const imports = file.statements.filter(ts.isImportDeclaration);
    const existing = imports.filter((n) => n.moduleSpecifier.text === 'node:crypto');
    const locals = nodeSystem.body.statements
        .filter(ts.isVariableStatement)
        .filter((s) => s.declarationList.declarations.some((d) => d.name.getText(file) === local));
    let binding, declaration;
    if(done) {
        assert.equal(locals.length, 0, 'crypto local remains');
        const imported = one(existing, 'crypto import');
        assert.equal(imported.getText(file), importText, 'crypto import moved');
        assert(ts.isNamespaceImport(imported.importClause.namedBindings), 'crypto must be a namespace import');
        const at = imports.indexOf(imported);
        assert.deepEqual(
            imports.slice(at - 3, at).map((n) => n.getText(file)),
            [
                'import * as _fs from "node:fs";',
                'import * as _path from "node:path";',
                'import * as _os from "node:os";',
            ],
            '93 import neighbors moved',
        );
        binding = imported.importClause.namedBindings.name;
    }
    else {
        assert.equal(existing.length, 0, 'crypto already imported');
        declaration = one(locals, 'crypto local');
        assert.equal(declaration.getText(file), declarationText, 'crypto declaration moved');
        assert.equal(declaration.declarationList.flags & ts.NodeFlags.Let, ts.NodeFlags.Let);
        assert.equal(declaration.declarationList.declarations.length, 1);
        binding = declaration.declarationList.declarations[0].name;
    }
    const symbol = checker.getSymbolAtLocation(binding);
    assert(symbol, 'crypto binding has no symbol');
    const identifiers = nodes(ts, file, (n) => ts.isIdentifier(n) && n.text === local);
    const uses = identifiers.filter((n) => n !== binding);
    const roles = [];
    for(const use of uses) {
        const parent = use.parent;
        let role;
        if(done) {
            assert(
                ts.isPropertyAccessExpression(parent) && parent.expression === use,
                'collision or bare namespace use: _crypto',
            );
            assert.equal(parent.name.text, 'createHash', 'crypto member moved');
            role = 'qualified receiver';
        }
        else if(
            ts.isBinaryExpression(parent) &&
            parent.left === use &&
            parent.operatorToken.kind === ts.SyntaxKind.EqualsToken
        ) {
            assert(['require("crypto")', 'undefined'].includes(parent.right.getText(file)), 'crypto assignment moved');
            role = 'assignment';
        }
        else if(ts.isConditionalExpression(parent) && parent.condition === use) {
            assert.equal(parent.whenTrue.getText(file), 'createSHA256Hash');
            assert(
                ['generateDjb2Hash', 'undefined'].includes(parent.whenFalse.getText(file)),
                'crypto conditional moved',
            );
            role = 'condition';
        }
        else {
            assert(
                ts.isNonNullExpression(parent) &&
                    ts.isPropertyAccessExpression(parent.parent) &&
                    parent.parent.expression === parent &&
                    parent.parent.name.text === 'createHash',
                'collision or bare namespace use: _crypto',
            );
            role = 'checked qualified receiver';
        }
        assert.equal(checker.getSymbolAtLocation(use), symbol, 'captured or shadowed use: _crypto');
        roles.push(role);
    }
    assert.deepEqual(
        roles.sort(),
        done
            ? ['qualified receiver']
            : ['assignment', 'assignment', 'checked qualified receiver', 'condition', 'condition'],
        'crypto reference roles moved',
    );
    const sha = one(
        nodes(ts, nodeSystem, (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'createSHA256Hash'),
        'createSHA256Hash function',
    );
    const receiver = one(
        nodes(ts, sha, (n) => ts.isIdentifier(n) && n.text === local),
        'hash receiver',
    );
    const access = done ? receiver.parent : receiver.parent.parent;
    assert(
        ts.isCallExpression(access.parent) &&
            access.parent.expression === access &&
            access.parent.arguments.length === 1 &&
            access.parent.arguments[0].getText(file) === '"sha256"',
        'SHA-256 call moved',
    );
    return {
        declaration,
        nodeSystem,
        receiver,
        evidence: {
            binding: done ? 'namespace import' : 'local let',
            references: uses.length,
            roles,
            allUsesResolveToBinding: true,
            otherDeclarations: 0,
            qualifiedUses: done ? 1 : 0,
            bareNamespaceUses: 0,
        },
    };
}
function plannedProgram(program, file, text) {
    const host = ts.createCompilerHost(program.getCompilerOptions(), true);
    recordreplay.virtualHost(host, file.fileName);
    const original = host.getSourceFile.bind(host);
    host.getSourceFile = (name, language, onError, shouldCreateNewSourceFile) =>
        path.resolve(name) === path.resolve(file.fileName)
            ? ts.createSourceFile(name, text, language, true)
            : original(name, language, onError, shouldCreateNewSourceFile);
    return ts.createProgram(program.getRootFileNames(), program.getCompilerOptions(), host);
}
function adapt(tree, options = {}) {
    assert.equal(ts.version, '6.0.3');
    const program = compiler(tree, ts);
    const file = program.getSourceFile(path.join(tree, manifest[0].file));
    assert(file && !file.parseDiagnostics.length, 'cannot parse sys.ts');
    assert(!file.text.includes('\r\n') || !file.text.replace(/\r\n/g, '').includes('\n'), 'mixed line endings');
    const owner = one(
        nodes(ts, file, (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getNodeSystem'),
        'getNodeSystem',
    );
    const digest = hash(ownerText(owner.getText(file)));
    if(options.pinOnly && digest !== manifest[0].ownerBeforeSha256) {
        const restored = require('../93-builtin-imports/adapt.cjs').restoreWriter(file.text);
        const restoredFile = ts.createSourceFile('sys.ts', restored, ts.ScriptTarget.Latest, true);
        const legacy = one(
            nodes(ts, restoredFile, (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getNodeSystem'),
            'legacy predecessor',
        );
        assert.equal(
            hash(ownerText(legacy.getText(restoredFile))),
            manifest[0].ownerBeforeSha256,
            'pin predecessor changed beyond writer construction',
        );
    }
    else
        assert(
            [manifest[0].ownerBeforeSha256, manifest[0].ownerAfterSha256].includes(digest),
            'uninventoried owner: getNodeSystem',
        );
    const done = !options.pinOnly && digest === manifest[0].ownerAfterSha256;
    if(!options.pinOnly)
        assert.equal(
            ownerText(owner.getText(file)),
            done ? manifest[0].ownerAfterText : manifest[0].ownerBeforeText,
            'owner text drift',
        );
    const imports = file.statements.filter(
        (n) => ts.isImportDeclaration(n) && n.moduleSpecifier.text.startsWith('node:'),
    );
    assert.equal(
        hash(imports.map((n) => n.getText(file)).join('\n')),
        done ? manifest[0].importsAfterSha256 : manifest[0].importsBeforeSha256,
        'uninventoried node: import block',
    );
    const checked = validateBindings(program, file, done);
    const edits = [];
    if(!done) {
        const newline = file.text.includes('\r\n') ? '\r\n' : '\n';
        const block = blockLines.join(newline) + newline;
        const start = file.text.indexOf(block);
        assert(start >= 0 && file.text.indexOf(block, start + 1) < 0, 'crypto optional-load block moved');
        edits.push({ start, end: start + block.length, text: '' });
        const os = one(
            file.statements
                .filter(ts.isImportDeclaration)
                .filter((n) => n.getText(file) === 'import * as _os from "node:os";'),
            '93 os import',
        );
        edits.push({ start: os.end, end: os.end, text: newline + importText });
        for(const [before, after] of [
            ['createHash: _crypto ? createSHA256Hash : generateDjb2Hash', 'createHash: createSHA256Hash'],
            ['createSHA256Hash: _crypto ? createSHA256Hash : undefined', 'createSHA256Hash'],
        ]) {
            const property = one(
                nodes(ts, checked.nodeSystem, (n) => ts.isPropertyAssignment(n) && n.getText(file) === before),
                before,
            );
            edits.push({ start: property.getStart(file), end: property.end, text: after });
        }
        const nonNull = checked.receiver.parent;
        edits.push({ start: nonNull.getStart(file), end: nonNull.end, text: local });
    }
    const osImport = one(
        file.statements
            .filter(ts.isImportDeclaration)
            .filter((n) => n.getText(file) === 'import * as _os from "node:os";'),
        '93 os import',
    );
    const newline = file.text.includes('\r\n') ? '\r\n' : '\n';
    edits.push(...recordreplay.edits(file, owner, osImport, newline, done));
    let importInsertions = 0;
    let recordreplayImports = 0;
    for(const edit of edits) {
        const inOwner =
            edit.start >= owner.getStart(file) &&
            edit.start < owner.end &&
            edit.end >= edit.start &&
            edit.end <= owner.end;
        const importInsertion =
            edit.start === osImport.end && edit.end === osImport.end && edit.text === newline + importText;
        const recordreplayImport = recordreplay.importEdit(osImport, newline, edit);
        assert(inOwner || importInsertion || recordreplayImport, 'edit outside getNodeSystem and pinned import edits');
        if(recordreplayImport) recordreplayImports++;
        if(importInsertion) importInsertions++;
    }
    assert.equal(importInsertions, done ? 0 : 1, 'crypto import insertion count moved');
    assert.equal(recordreplayImports, done ? 0 : 1, 'recordreplay import edit count moved');
    let text = file.text,
        boundary = text.length;
    for(const edit of edits.sort((a, b) => b.start - a.start)) {
        assert(edit.end <= boundary, 'overlapping crypto edits');
        text = text.slice(0, edit.start) + edit.text + text.slice(edit.end);
        boundary = edit.start;
    }
    if(!done) text = forwardWatchDirectory(forwardResolveHost(annotateRequire(text)));
    validateWatchDirectory(text);
    const changedFile = ts.createSourceFile(file.fileName, text, ts.ScriptTarget.Latest, true);
    const changedOwner = one(
        nodes(ts, changedFile, (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'getNodeSystem'),
        'changed getNodeSystem',
    );
    if(!options.pinOnly) {
        assert.equal(
            hash(ownerText(changedOwner.getText(changedFile))),
            manifest[0].ownerAfterSha256,
            'unreviewed crypto owner change',
        );
        assert.equal(ownerText(changedOwner.getText(changedFile)), manifest[0].ownerAfterText, 'unreviewed owner text');
    }
    const changedImports = changedFile.statements.filter(
        (n) => ts.isImportDeclaration(n) && n.moduleSpecifier.text.startsWith('node:'),
    );
    assert.equal(
        hash(changedImports.map((n) => n.getText(changedFile)).join('\n')),
        manifest[0].importsAfterSha256,
        'unreviewed crypto import change',
    );
    assert.equal(ts.createSourceFile(file.fileName, text, ts.ScriptTarget.Latest, true).parseDiagnostics.length, 0);
    const planned = plannedProgram(program, file, text);
    const post = validateBindings(planned, planned.getSourceFile(file.fileName), true);
    const recordreplayEvidence = recordreplay.validate(planned, planned.getSourceFile(file.fileName), post.nodeSystem);
    assert.equal(fs.readFileSync(file.fileName, 'utf8'), file.text, 'source changed while planning');
    // Validate all original bindings, planned bindings and scoped hashes before the sole write.
    if(options.pinOnly) {
        const pin = {
            ...manifest[0],
            ownerBeforeSha256: digest,
            ownerAfterSha256: hash(ownerText(changedOwner.getText(changedFile))),
            ownerBeforeText: ownerText(owner.getText(file)),
            ownerAfterText: ownerText(changedOwner.getText(changedFile)),
        };
        fs.writeFileSync(path.join(__dirname, 'proofs/targets.json'), JSON.stringify([pin], null, 2) + '\n');
        return { pinsRegenerated: true, sourceWrites: 0, watchDirectory1533Preserved: true };
    }
    recordreplay.write(file, done);
    if(edits.length) fs.writeFileSync(file.fileName, text);
    return {
        files: edits.length ? 2 : 0,
        javascriptChanging: true,
        recordreplay: recordreplayEvidence,
        before: checked.evidence,
        after: post.evidence,
    };
}
module.exports = {
    adapt,
    validateBindings,
    plannedProgram,
    blockLines,
    importText,
    annotateRequire,
    requireBefore,
    requireAfter,
    forwardResolveHost,
    forwardWatchDirectory,
    validateWatchDirectory,
    watchDirectoryProperty,
};
if(require.main === module) {
    if(process.argv[2] === '--pin') {
        assert.equal(process.argv.length, 4);
        console.log(JSON.stringify(adapt(path.resolve(process.argv[3]), { pinOnly: true })));
        process.exit(0);
    }
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2])), null, 2));
}
