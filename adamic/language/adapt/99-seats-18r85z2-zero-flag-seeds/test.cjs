'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan, relative, resolveAnchor } = require('./adapt.cjs');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');

const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-18r85z2-zero-flag-seeds';
function snapshot(side) {
    return execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${relative}`], {
        encoding: 'utf8',
        maxBuffer: 8 * 1024 * 1024,
    });
}

const rows = [
    ['let flags = 0 as TypeFlags;', 'let flags: TypeFlags = 0 as number;'],
    ['let combinedFlags = 0 as ElementFlags;', 'let combinedFlags: ElementFlags = 0 as number;'],
    [
        'const includes = addTypesToUnion(typeSet, 0 as TypeFlags, types);',
        'const includes = addTypesToUnion(typeSet, 0 as number, types);',
    ],
    [
        'const includes = addTypesToIntersection(typeMembershipMap, 0 as TypeFlags, types);',
        'const includes = addTypesToIntersection(typeMembershipMap, 0 as number, types);',
    ],
    [
        'return reduceLeft(types, (flags, t) => flags | (t.flags & TypeFlags.Union ? getCombinedTypeFlags((t as UnionType).types) : t.flags), 0 as TypeFlags);',
        'return reduceLeft(types, (flags: TypeFlags, t) => flags | (t.flags & TypeFlags.Union ? getCombinedTypeFlags((t as UnionType).types) : t.flags), 0 as number);',
    ],
    [
        'let allTypeFlags: TypeFlags = reduceLeft(constraintTypes, (flags, t) => flags | t.flags, 0 as TypeFlags);',
        'let allTypeFlags: TypeFlags = reduceLeft(constraintTypes, (flags: TypeFlags, t) => flags | t.flags, 0 as number);',
    ],
    [
        'links.requestedExternalEmitHelpers ??= 0 as ExternalEmitHelpers;',
        'links.requestedExternalEmitHelpers ??= 0 as number;',
    ],
];

const lineBreak = /\r\n|[\n\r\u2028\u2029]/;
const lines = (text) => text.split(lineBreak);

function statementSpans(text, side) {
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'snapshot syntax');
    const anchors = rows.map((_, index) => resolveAnchor(source, index));
    return anchors.map((node, index) => {
        const label = `row ${index + 1} ${side === 0 ? 'before' : 'after'}`;
        assert.equal(node.getText(source), rows[index][side], `${label}: unexpected statement spelling`);
        return [node.getStart(source), node.end];
    });
}

function expectedSnapshot(input, output) {
    const beforeSpans = statementSpans(input, 0);
    statementSpans(output, 1);
    const edits = rows.map(([, adapted], index) => {
        const [start, end] = beforeSpans[index];
        return { start, end, adapted };
    });
    let expected = input;
    for(const { start, end, adapted } of edits.sort((a, b) => b.start - a.start)) {
        expected = expected.slice(0, start) + adapted + expected.slice(end);
    }
    assert.equal(lines(output).length, lines(input).length);
    return expected;
}

const before = snapshot('before');
const after = snapshot('after');
assert.equal(after, expectedSnapshot(before, after));
for(const [index] of rows.entries()) console.log(`PASS site ${index + 1}: exact statements`);
console.log('PASS exact replacements and line count');

const newline = lineBreak.exec(before)?.[0] ?? '\n';
const comment = `// ${rows[0][0]}${newline}`;
const beforeComment = comment + before;
const afterComment = plan(beforeComment);
assert.equal(afterComment, expectedSnapshot(beforeComment, comment + after));
assert.equal(afterComment, comment + after);
console.log('PASS preceding comment leaves exact-line oracle unchanged');

const blockComment = ['/*', rows[0][0], '*/', ''].join(newline);
assert.equal(plan(blockComment + before), expectedSnapshot(blockComment + before, blockComment + after));
console.log('PASS block comment preserves exact statement text and bytes');

for(const [name, separator] of [
    ['U+2028', '\u2028'],
    ['U+2029', '\u2029'],
]) {
    const input = lines(before).join(separator);
    const output = lines(after).join(separator);
    assert.equal(plan(input), expectedSnapshot(input, output));
    assert.equal(plan(input), output);
    console.log(`PASS ${name} line delimiters preserved`);
}

const inlineTwin = `function unrelated() { ${rows[0][0]} }${newline}`;
const twinInput = before + newline + inlineTwin;
const twinOutput = after + newline + inlineTwin;
assert.equal(plan(twinInput), expectedSnapshot(twinInput, twinOutput));
assert.equal(plan(twinInput), twinOutput);
assert.equal(plan(twinOutput), twinOutput);
checkCli(twinInput, twinOutput);
checkCli(twinOutput, twinOutput);
console.log('PASS unrelated inline twin preserved by planner, CLI and snapshot oracle');

assert.equal(plan(before), after);
assert.equal(plan(after), after);
console.log('PASS replay and idempotence');

const options = { target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.ESNext };
const javascript = (text) => ts.transpileModule(text, { compilerOptions: options }).outputText;
assert.equal(javascript(before), javascript(after));
console.log('PASS stock transpileModule JavaScript identity');

const beforeSpans = statementSpans(before, 0);

function helpersConditional(text) {
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    const matches = [];
    function visit(node) {
        if(ts.isIfStatement(node) && node.expression.getText(source) === 'helpersModule !== unknownSymbol') {
            matches.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(matches.length, 1, 'independent helpers conditional');
    return matches[0];
}

function addElse(text) {
    const end = helpersConditional(text).thenStatement.end;
    return (
        text.slice(0, end) +
        ' else {' +
        newline +
        '                    const links = {requestedExternalEmitHelpers: undefined as ExternalEmitHelpers | undefined};' +
        newline +
        '                    ' +
        rows[6][0] +
        newline +
        '                }' +
        text.slice(end)
    );
}

const bothArms = addElse(before);
const wrongBefore = rows[6][0].replace('0 as ExternalEmitHelpers', '0x0 as ExternalEmitHelpers');
const originalSlot = helpersConditional(bothArms).thenStatement.statements[1];
assert.equal(originalSlot.getText(), rows[6][0]);
assert.deepEqual([originalSlot.getStart(), originalSlot.end], beforeSpans[6]);
function replaceOriginalSlot(replacement) {
    return bothArms.slice(0, originalSlot.getStart()) + replacement + bothArms.slice(originalSlot.end);
}
const wrongArm = replaceOriginalSlot(wrongBefore);
const wrongArmMessage = /row 7: unexpected statement spelling: .*0x0 as ExternalEmitHelpers/;
assert.throws(() => plan(wrongArm), wrongArmMessage, 'opposite-arm: reject the drifted then slot');
checkCli(wrongArm, wrongArm, wrongArmMessage);
const bothAdapted = plan(bothArms);
const branches = helpersConditional(bothAdapted);
assert.equal(branches.thenStatement.statements[1].getText(), rows[6][1], 'opposite-arm: edit the then slot');
assert.equal(branches.elseStatement.statements[1].getText(), rows[6][0], 'opposite-arm: preserve the else slot');
assert.equal(bothAdapted, addElse(after));
assert.equal(bothAdapted, expectedSnapshot(bothArms, addElse(after)));
console.log('PASS opposite-arm drift refuses in planner and CLI, original slot independently verified');

const prepended = inlineTwin + before;
const shifted = /row 1: missing anchor at statements\[40\]/;
assert.throws(() => plan(prepended), shifted);
checkCli(prepended, prepended, shifted);
console.log('PASS prepended inline twin shifts the pinned list index and refuses');

const [, duplicateEnd] = beforeSpans[2];
const duplicate = before.slice(0, duplicateEnd) + newline + rows[2][0] + before.slice(duplicateEnd);
const [, adaptedEnd] = statementSpans(after, 1)[2];
const duplicateAfter = after.slice(0, adaptedEnd) + newline + rows[2][0] + after.slice(adaptedEnd);
assert.equal(plan(duplicate), duplicateAfter);
console.log('PASS adjacent seed at another list index is preserved');

const refusals = [
    ['a', 0, rows[0][0].replace('0 as TypeFlags', '1 as TypeFlags'), /row 1: unexpected statement spelling:/],
    ['b', 4, rows[4][0].replace('reduceLeft(', 'reduceLeft<Type, number>('), /row 5: unexpected statement spelling:/],
    ['c', 1, rows[1][0].replace('combinedFlags =', 'combinedFlags: number ='), /row 2: unexpected statement spelling:/],
    ['e', 6, rows[6][1], /mixed original and adapted statements/],
    ['f', 5, rows[5][0].replace('reduceLeft', 'reduceRight'), /row 6: unexpected statement spelling:/],
    ['g', 0, rows[0][0].replace('0 as TypeFlags', '0x0 as TypeFlags'), /row 1: unexpected statement spelling:/],
    ['h', 0, `(() => { ${rows[0][0]} })();`, /row 1: missing anchor at statements\[1\]/, true],
    ['i', 0, `class Neighbor { static { ${rows[0][0]} } }`, /row 1: missing anchor at statements\[1\]/, true],
    [
        'j',
        0,
        `function other() { function formatUnionTypes() { ${rows[0][0]} } }`,
        /row 1: missing anchor at statements\[1\]/,
        true,
    ],
];
function checkCli(input, expected, message) {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'zero-flag-refusal-'));
    try {
        const file = path.join(scratch, relative);
        fs.mkdirSync(path.dirname(file), { recursive: true });
        const bytes = Buffer.from(input, 'utf8');
        fs.writeFileSync(file, bytes);
        const mtime = fs.statSync(file, { bigint: true }).mtimeNs;
        const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch], { encoding: 'utf8' });
        assert.ifError(result.error);
        assert.equal(result.status, message ? 1 : 0, result.stderr);
        if(message) {
            const errorLine = result.stderr.split(lineBreak).find((line) => line.startsWith('Error: '));
            assert.match(errorLine ?? '', message);
        }
        assert.deepEqual(fs.readFileSync(file), Buffer.from(expected, 'utf8'));
        if(expected === input) assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, mtime);
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}

for(const [label, index, replacement, message, cli] of refusals) {
    const [start, end] = beforeSpans[index];
    const input = before.slice(0, start) + replacement + before.slice(end);
    assert.throws(() => plan(input), message);
    if(cli) checkCli(input, input, message);
    console.log(
        `PASS refusal ${label}${cli ? ' (planner and CLI, bytes and mtime preserved)' : ''}: ${message.source}`,
    );
}

// Wrap the declaration itself so the nearest owner name stays the same.
const source = ts.createSourceFile(relative, before, ts.ScriptTarget.Latest, true);
const [firstStart] = beforeSpans[0];
let firstOwner;
function findOwner(node) {
    if(node.getStart(source) > firstStart || node.end <= firstStart) return;
    if(ts.isFunctionDeclaration(node)) firstOwner = node;
    ts.forEachChild(node, findOwner);
}
findOwner(source);
assert.equal(firstOwner?.name?.text, 'formatUnionTypes');
const start = firstOwner.getStart(source);
const ownerText = before.slice(start, firstOwner.end);
for(const [label, wrapper] of [
    ['if block', 'if (true) {'],
    ['bare block', '{'],
]) {
    const moved = before.slice(0, start) + wrapper + newline + ownerText + newline + '}' + before.slice(firstOwner.end);
    const message = /row 1: missing anchor at statements\[504\]/;
    assert.throws(() => plan(moved), message);
    checkCli(moved, moved, message);
    console.log(`PASS refusal k (${label}, planner and CLI, bytes and mtime preserved)`);
}

const renamedOwner =
    before.slice(0, start) +
    `function formatUnionTypes() { ${rows[0][0]} }` +
    newline +
    '    ' +
    before.slice(start, firstOwner.name.getStart(source)) +
    'renamedFormatUnionTypes' +
    before.slice(firstOwner.name.end);
const renamedMessage = /row 1: missing anchor at statements\[1\]/;
assert.throws(() => plan(renamedOwner), renamedMessage);
checkCli(renamedOwner, renamedOwner, renamedMessage);
console.log('PASS renamed-owner substitution refuses in planner and CLI without writing');
