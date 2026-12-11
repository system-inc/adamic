'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const file = 'src/compiler/transformers/generators.ts';
const ref = 'refs/stage3/99-seats-m7f14zv-operation-records';
const snapshot = (side, source = file) =>
    execFileSync('git', ['-C', process.argv[2], 'show', ref + '-' + side + ':' + source], { encoding: 'utf8' });
const before = snapshot('before');
const after = snapshot('after');
const statements = [
    [
        'type OperationArguments = [Label] | [Label, Expression] | [Statement] | [Expression | undefined] | [Expression, Expression];',
        'type OperationArguments = { readonly opcode: OpCode.Statement; readonly args: readonly [Statement]; } | { readonly opcode: OpCode.Assign; readonly args: readonly [Expression, Expression]; } | { readonly opcode: OpCode.Break; readonly args: readonly [Label]; } | { readonly opcode: OpCode.BreakWhenTrue; readonly args: readonly [Label, Expression]; } | { readonly opcode: OpCode.BreakWhenFalse; readonly args: readonly [Label, Expression]; } | { readonly opcode: OpCode.Yield; readonly args: readonly [Expression | undefined]; } | { readonly opcode: OpCode.YieldStar; readonly args: readonly [Expression | undefined]; } | { readonly opcode: OpCode.Return; readonly args: readonly [Expression | undefined]; } | { readonly opcode: OpCode.Throw; readonly args: readonly [Expression]; };',
    ],
    [
        'emitWorker(OpCode.Statement, [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))]);',
        'emitWorker(OpCode.Statement, { opcode: OpCode.Statement, args: [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))] });',
    ],
    [
        'emitWorker(OpCode.Statement, [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))]);',
        'emitWorker(OpCode.Statement, { opcode: OpCode.Statement, args: [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))] });',
    ],
    [
        'emitWorker(OpCode.Statement, [node]);',
        'emitWorker(OpCode.Statement, { opcode: OpCode.Statement, args: [node] });',
    ],
    [
        'emitWorker(OpCode.Assign, [left, right], location);',
        'emitWorker(OpCode.Assign, { opcode: OpCode.Assign, args: [left, right] }, location);',
    ],
    [
        'emitWorker(OpCode.Break, [label], location);',
        'emitWorker(OpCode.Break, { opcode: OpCode.Break, args: [label] }, location);',
    ],
    [
        'emitWorker(OpCode.BreakWhenTrue, [label, condition], location);',
        'emitWorker(OpCode.BreakWhenTrue, { opcode: OpCode.BreakWhenTrue, args: [label, condition] }, location);',
    ],
    [
        'emitWorker(OpCode.BreakWhenFalse, [label, condition], location);',
        'emitWorker(OpCode.BreakWhenFalse, { opcode: OpCode.BreakWhenFalse, args: [label, condition] }, location);',
    ],
    [
        'emitWorker(OpCode.YieldStar, [expression], location);',
        'emitWorker(OpCode.YieldStar, { opcode: OpCode.YieldStar, args: [expression] }, location);',
    ],
    [
        'emitWorker(OpCode.Yield, [expression], location);',
        'emitWorker(OpCode.Yield, { opcode: OpCode.Yield, args: [expression] }, location);',
    ],
    [
        'emitWorker(OpCode.Return, [expression], location);',
        'emitWorker(OpCode.Return, { opcode: OpCode.Return, args: [expression] }, location);',
    ],
    [
        'emitWorker(OpCode.Throw, [expression], location);',
        'emitWorker(OpCode.Throw, { opcode: OpCode.Throw, args: [expression] }, location);',
    ],
    [
        'const args = operationArguments![operationIndex]!;',
        'const { opcode: code, args } = operationArguments![operationIndex]!;',
    ],
    ['if (opcode === OpCode.Statement) {', 'if (code === OpCode.Statement) {'],
    ['return writeStatement(args[0] as Statement);', 'return writeStatement(args[0]);'],
    ['switch (opcode) {', 'switch (code) {'],
    [
        'return writeAssign(args[0] as Expression, args[1] as Expression, location);',
        'return writeAssign(args[0], args[1] as Expression, location);',
    ],
    ['return writeYield(args[0] as Expression, location);', 'return writeYield(args[0], location);'],
    ['return writeReturn(args[0] as Expression, location);', 'return writeReturn(args[0], location);'],
    ['return writeThrow(args[0] as Expression, location);', 'return writeThrow(args[0], location);'],
    [
        'function writeYield(expression: Expression, operationLocation: Readonly<TextRange> | undefined): void {',
        'function writeYield(expression: Expression | undefined, operationLocation: Readonly<TextRange> | undefined): void {',
    ],
];

let fails = 0;
function row(label, check) {
    try {
        check();
        console.log('PASS ' + label);
    }
    catch(error) {
        fails++;
        console.log('FAIL ' + label + ' | ' + JSON.stringify(error.message));
    }
}

const lines = (text) => text.split(/\r?\n/);
function occurrences(text, statement, owner) {
    if(!owner) return lines(text).filter((line) => line.trim() === statement);
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    const matches = [];
    walk(source, (node) => {
        if(!ts.isExpressionStatement(node) || node.getText(source) !== statement) return;
        const names = [];
        for(let parent = node.parent; parent; parent = parent.parent) {
            if(ts.isFunctionDeclaration(parent)) names.unshift(parent.name?.text);
        }
        if(names.join('.') === owner) matches.push(node.getText(source));
    });
    return matches;
}
const commaOwners = ['transformGenerators.visitCommaExpression.visit', 'transformGenerators.visitCommaListExpression'];
for(const [old, updated] of statements) {
    const owner = old.includes('factory.inlineExpressions(pendingExpressions)') ? commaOwners.shift() : undefined;
    const label = owner ? owner + ' ' : '';
    row('before ' + label + old, () => assert.equal(occurrences(before, old, owner).length, 1));
    row('after ' + label + updated, () => assert.equal(occurrences(after, updated, owner).length, 1));
    if(updated.startsWith('emitWorker')) {
        const opcode = /^emitWorker\(OpCode\.(\w+)/.exec(updated)[1];
        row('producer opcode ' + label + updated, () => {
            const [actual] = occurrences(after, updated, owner);
            const fields = /^emitWorker\(OpCode\.(\w+), \{ opcode: OpCode\.(\w+), args:/.exec(actual?.trim());
            assert(fields && fields[1] === opcode && fields[2] === opcode, 'missing or inconsistent opcode');
        });
    }
}
const expected = statements.reduce((text, [old, updated]) => text.replace(old, () => updated), before);
row('only literal statement edits, same line count', () => {
    assert(expected === after, 'snapshot differs from the literal edits');
    assert.equal(lines(before).length, lines(after).length);
});
row('plan(before) equals after', () => assert(plan(before) === after, 'different bytes'));
row('plan(after) equals after', () => assert(plan(after) === after, 'different bytes'));

function transpile(text) {
    return ts.transpileModule(text, {
        fileName: file,
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
    }).outputText;
}
const beforeJS = transpile(before);
const afterJS = transpile(after);
const beforeLines = lines(beforeJS);
const afterLines = lines(afterJS);
const expectedJS = statements.filter(
    ([old]) =>
        old.startsWith('emitWorker') ||
        old.startsWith('const args =') ||
        old.startsWith('if (opcode') ||
        old.startsWith('switch (opcode'),
);
row('JavaScript changed only at eleven producers and three decoder statements', () => {
    assert.equal(beforeLines.length, afterLines.length);
    const changed = beforeLines.flatMap((line, i) => (line === afterLines[i] ? [] : [i]));
    assert.equal(changed.length, expectedJS.length);
    const expectedLines = lines(transpile(expected));
    for(const i of changed) {
        const actual = beforeLines[i].trim();
        console.log('JS ' + (i + 1) + ' ' + actual + ' => ' + afterLines[i].trim());
        assert.equal(afterLines[i], expectedLines[i], 'unexpected JavaScript substitution on line ' + (i + 1));
        assert(
            /^(emitWorker\(|const args =|if \(opcode |switch \(opcode)/.test(actual),
            'unexpected JavaScript line ' + (i + 1),
        );
    }
});

// This declaration was added by 99-seats-build22-85-original-node.
const helperFile = 'src/compiler/utilitiesPublic.ts';
const helperName = 'getOriginalNodeWithoutPredicate';
const namespaceImport = '../_namespaces/ts.js';
const stockNames = new Set(Object.keys(ts));

function missingImports(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    const declarations = source.statements.filter(
        (node) => ts.isImportDeclaration(node) && node.moduleSpecifier.text === namespaceImport,
    );
    assert.equal(declarations.length, 1, 'expected one compiler namespace import');
    const clause = declarations[0].importClause;
    assert(clause && !clause.name && ts.isNamedImports(clause.namedBindings));
    return clause.namedBindings.elements
        .filter((specifier) => !clause.isTypeOnly && !specifier.isTypeOnly)
        .map((specifier) => (specifier.propertyName || specifier.name).text)
        .filter((name) => !stockNames.has(name))
        .sort();
}

function helperDeclaration(side) {
    const source = ts.createSourceFile(helperFile, snapshot(side, helperFile), ts.ScriptTarget.Latest, true);
    const implementations = source.statements.filter(
        (node) =>
            ts.isFunctionDeclaration(node) &&
            node.name?.text === helperName &&
            node.body &&
            node.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.ExportKeyword),
    );
    assert.equal(implementations.length, 1, 'expected one exported helper implementation');
    const node = implementations[0];
    return {
        text: node.getText(source),
        line: source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1,
    };
}

const missing = missingImports(before);
assert.deepEqual(missingImports(after), missing, 'missing import names differ across snapshots');
assert.deepEqual(missing, [helperName], 'unexpected adapter-only runtime imports');
const beforeHelper = helperDeclaration('before');
const afterHelper = helperDeclaration('after');
assert.equal(afterHelper.text, beforeHelper.text, 'helper differs across snapshots');
const supplied = {};
const helperJS = ts.transpileModule(beforeHelper.text, {
    fileName: helperFile,
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
}).outputText;
// The function walks node.original using only its own parameter.
vm.runInNewContext(helperJS, { exports: supplied }, { filename: helperFile + ':' + beforeHelper.line });
assert.equal(typeof supplied[helperName], 'function');
console.log(
    'SUPPLIED ' + helperName + ' ' + helperFile + ':' + beforeHelper.line + ' from 99-seats-build22-85-original-node',
);

function load(js, recordOperation) {
    const exports = {};
    vm.runInNewContext(
        js,
        {
            exports,
            recordOperation,
            require(id) {
                assert.equal(id, '../_namespaces/ts.js');
                return new Proxy(ts, {
                    get(object, name, receiver) {
                        if(Object.hasOwn(supplied, name)) return supplied[name];
                        assert(name in object, 'missing stock export ' + String(name));
                        return Reflect.get(object, name, receiver);
                    },
                });
            },
        },
        { filename: 'generators.js' },
    );
    return exports.transformGenerators;
}
const stock = load(beforeJS);
const adapted = load(afterJS);
const options = { target: ts.ScriptTarget.ES5, ignoreDeprecations: '6.0' };
const sourceFor = (text) => ts.createSourceFile('example.ts', text, ts.ScriptTarget.Latest, true);
const printer = ts.createPrinter();
function walk(node, callback) {
    callback(node);
    ts.forEachChild(node, (child) => walk(child, callback));
}
function measure(source, factory, input) {
    let stage = 'transform';
    try {
        const transform = ts.transform(source, [factory], options);
        try {
            stage = 'walk';
            const nodes = [];
            walk(transform.transformed[0], (node) =>
                nodes.push({
                    kind: node.kind,
                    reused: input.has(node) ? node : undefined,
                    keys: Object.keys(node).join(','),
                }),
            );
            stage = 'print';
            return { nodes, printed: printer.printFile(transform.transformed[0]) };
        }
        finally {
            transform.dispose();
        }
    }
    catch(error) {
        if(error.message.startsWith('missing stock export ')) throw error;
        const point = error.stack
            ?.split('\n')
            .find((line) => line.includes('(generators.js:'))
            ?.trim();
        return { failure: JSON.stringify([stage, error.name, error.message, point]) };
    }
}

const cases = {
    bare: 'function* g(){ before(); yield; between(); return; }',
    assignment: 'function* g(){ let value; value = yield 1; return value || (yield 2); }',
    returnValue: 'function* g(){ yield 1; return 2; }',
    delegate: 'function* source(){ yield 1; } function* g(){ yield* [1,2]; yield* source(); }',
    throwing: "function* g(){ yield 1; throw new Error('boom'); }",
    comma: 'function* g(){ return (before(), yield 1, after()); }',
    commaList: 'function* g(){ return (before(), yield 1, after()); }',
    branches:
        'function* g(x){ if(x) { yield 1; } else { yield 2; } while(x){ yield x; x--; } for(let i=0;i<2;i++){ yield i; } for(const k in x){ yield k; } }',
    switchLabels:
        'function* g(x){ outer: for(let i=0;i<4;i++){ switch(x){ case 1: yield i; continue outer; case 2: yield x; break outer; default: yield 0; } } }',
    protected: 'function* g(){ try { yield 1; } catch(e) { yield e; } finally { yield 3; } }',
    nested: 'function* g(){ function* inner(){ yield 1; } yield* inner(); }',
    recoverySemicolon: 'function* g() { yield*; }',
    recoveryBrace: 'function* g() { yield* }',
    recoveryWithYield: 'function* g() { yield* ; yield; }',
};

function inputFor(label, text) {
    const source = sourceFor(text);
    if(label === 'commaList') {
        const fn = source.statements[0];
        const ret = fn.body.statements[0];
        const expr = ret.expression.expression;
        const operands = [expr.left.left, expr.left.right, expr.right];
        const comma = ts.factory.createCommaListExpression(operands);
        const body = ts.factory.updateBlock(fn.body, [ts.factory.updateReturnStatement(ret, comma)]);
        const updated = ts.factory.updateFunctionDeclaration(
            fn,
            fn.modifiers,
            fn.asteriskToken,
            fn.name,
            fn.typeParameters,
            fn.parameters,
            fn.type,
            body,
        );
        return ts.factory.updateSourceFile(source, [updated]);
    }
    return source;
}

const opcodes = [
    'Nop',
    'Statement',
    'Assign',
    'Break',
    'BreakWhenTrue',
    'BreakWhenFalse',
    'Yield',
    'YieldStar',
    'Return',
    'Throw',
    'Endfinally',
];
function trace(text) {
    const anchor = 'const opcode = operations![operationIndex];';
    assert.equal(occurrences(text, anchor).length, 1);
    return transpile(text.replace(anchor, anchor + ' recordOperation(opcode);'));
}
const traced = [trace(before), trace(after)];
const events = new Map();
const outcomes = new Map();
for(const [label, text] of Object.entries(cases)) {
    const source = inputFor(label, text);
    const input = new Set();
    walk(source, (n) => input.add(n));
    const a = measure(source, stock, input);
    const b = measure(source, adapted, input);
    outcomes.set(label, [a, b]);
    row(label + ' opcode trace', () => {
        const sequences = traced.map((js) => {
            const seen = [];
            const result = measure(
                inputFor(label, text),
                load(js, (code) => seen.push(code)),
                new Set(),
            );
            assert(result.printed !== undefined, result.failure);
            return seen;
        });
        events.set(label, sequences);
        console.log('OPCODES ' + label + ' ' + sequences[0].map((code) => opcodes[code]).join(','));
        assert.equal(sequences[0].join(','), sequences[1].join(','), 'decoded opcode sequence differs');
    });
    row(label + ' printed JavaScript', () => {
        assert(a.printed !== undefined && b.printed !== undefined, a.failure || b.failure);
        assert(a.printed === b.printed, 'printed JavaScript differs');
    });
    row(label + ' input identity and kinds', () => {
        assert(a.nodes && b.nodes, a.failure || b.failure);
        assert.equal(a.nodes.length, b.nodes.length);
        for(const [i, node] of a.nodes.entries()) {
            assert.equal(node.kind, b.nodes[i].kind, 'kind at node ' + i);
            assert(node.reused === b.nodes[i].reused, 'input identity at node ' + i);
        }
    });
    row(label + ' key order', () => {
        assert(a.nodes && b.nodes, a.failure || b.failure);
        assert.equal(a.nodes.length, b.nodes.length);
        for(const [i, node] of a.nodes.entries()) assert.equal(node.keys, b.nodes[i].keys, 'keys at node ' + i);
    });
    row(label + ' stock TypeScript generators transform', () => {
        const builtIn = measure(inputFor(label, text), ts.transformGenerators, new Set());
        assert(
            builtIn.printed !== undefined && builtIn.printed === a.printed,
            builtIn.failure || 'stock output differs',
        );
    });
    row(label + ' property reads', () => {
        function observed(factory) {
            const candidate = inputFor(label, text);
            const reads = [];
            const wrapped = candidate.statements.map(
                (statement, index) =>
                    new Proxy(statement, {
                        get(target, key, receiver) {
                            reads.push(index + ':' + String(key));
                            return Reflect.get(target, key, receiver);
                        },
                    }),
            );
            candidate.statements = ts.factory.createNodeArray(wrapped);
            const result = measure(candidate, factory, new Set());
            assert(result.printed !== undefined, result.failure);
            return reads;
        }
        const left = observed(stock);
        const right = observed(adapted);
        assert(left.length > 0 && left.join('\n') === right.join('\n'), 'property-read sequence differs');
    });
}

const coverage = [
    ['Nop', 'assignment', 'case 1:'],
    ['Statement', 'bare', 'before();'],
    ['Assign', 'assignment', '_a = value;'],
    ['Break', 'switchLabels', '[3 /*break*/,'],
    ['BreakWhenTrue', 'assignment', '[3 /*break*/,'],
    ['BreakWhenFalse', 'branches', '[3 /*break*/,'],
    ['Yield', 'bare', '[4 /*yield*/]'],
    ['YieldStar', 'delegate', '[5 /*yield**/,'],
    ['Return', 'bare', '[2 /*return*/]'],
    ['Return with value', 'returnValue', '[2 /*return*/, 2]'],
    ['Throw', 'throwing', 'throw new Error'],
    ['Endfinally', 'protected', '[7 /*endfinally*/]'],
    ['Comma statement', 'comma', 'before();'],
];

for(const [opcode, label, fragment] of coverage) {
    row('coverage ' + opcode + ' ' + label + ' ' + fragment, () => {
        for(const result of outcomes.get(label)) assert(result.printed?.includes(fragment), 'missing fragment');
        const code = opcodes.indexOf(opcode);
        if(code !== -1) {
            const observed = events.get(label);
            assert(
                observed?.every((sequence) => sequence.includes(code)),
                'opcode did not decode in ' + label + ' (' + observed?.[0].map((i) => opcodes[i]).join(',') + ')',
            );
        }
    });
}

row('failure at transform of unsupported generator method', () => {
    const malformed = 'class C { *foo() { yield 1; } }';
    const a = measure(sourceFor(malformed), stock, new Set());
    const b = measure(sourceFor(malformed), adapted, new Set());
    assert(a.failure && a.failure === b.failure, 'different thrown errors');
    console.log('THROWN ' + a.failure);
});

const refusals = [
    [
        'a extra opcode',
        'Marks the end of a `finally` block',
        'Marks the end of a `finally` block\r\n    Extra,',
        /OpCode drift/,
    ],
    [
        'b extra tuple',
        '[Expression, Expression];',
        '[Expression, Expression] | [number, number];',
        /OperationArguments drift/,
    ],
    [
        'c extra call',
        'emitWorker(OpCode.Nop);',
        'emitWorker(OpCode.Nop); emitWorker(OpCode.Nop);',
        /expected thirteen emitWorker calls/,
    ],
    [
        'd mixed edit',
        'return writeYield(args[0] as Expression, location);',
        'return writeYield(args[0], location);',
        /partially adapted operation records/,
    ],
    [
        'f altered producer',
        'emitWorker(OpCode.Return, [expression], location);',
        'emitWorker(OpCode.Return, [expression!], location);',
        /emitReturn producer drift/,
    ],
    [
        'g removed break check',
        '                Debug.assert(typeof breakLabel === "number");',
        '',
        /writeOperation body drift/,
    ],
];
for(const [label, old, replacement, message] of refusals) {
    row('refusal ' + label, () => {
        assert(before.includes(old), 'missing fixture anchor');
        assert.throws(() => plan(before.replace(old, () => replacement)), message);
    });
}
row('refusal e changed writeYield body', () => {
    const pattern =
        /expression\r?\n\s*\? \[createInstruction\(Instruction.Yield\), expression\]\r?\n\s*: \[createInstruction\(Instruction.Yield\)\]/;
    assert(pattern.test(before), 'missing Yield expression');
    assert.throws(
        () => plan(before.replace(pattern, '[createInstruction(Instruction.Yield), expression]')),
        /writeYield body drift/,
    );
});
row('refusal h shadowed emitWorker', () => {
    const anchor = 'function visit(node: Expression) {';
    assert.equal(before.split(anchor).length, 2);
    const ending = before.includes('\r\n') ? '\r\n' : '\n';
    const declaration = [
        '            const emitWorker = (_opcode: OpCode, payload: unknown): void => {',
        '                emitStatement(factory.createExpressionStatement(factory.createStringLiteral(Array.isArray(payload) ? "tuple payload" : "record payload")));',
        '            };',
    ];
    const shadow = before.replace(anchor, anchor + ending + declaration.join(ending));
    const sourceLines = lines(shadow);
    const bindingLine = sourceLines.findIndex((line) => line.trim() === declaration[0].trim()) + 1;
    const callLine =
        sourceLines.findIndex((line) =>
            line.includes(
                'emitWorker(OpCode.Statement, [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))])',
            ),
        ) + 1;
    assert(bindingLine > 0 && callLine > bindingLine);
    assert.throws(() => plan(shadow), {
        message: `emitWorker call at line ${callLine} resolves to shadowing VariableDeclaration emitWorker at line ${bindingLine}`,
    });
});
if(fails) process.exitCode = 1;
