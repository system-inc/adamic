'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const file = 'src/compiler/transformers/generators.ts';

const enumText = [
    'const enum OpCode {',
    '    Nop,                    // No operation, used to force a new case in the state machine',
    '    Statement,              // A regular javascript statement',
    '    Assign,                 // An assignment',
    '    Break,                  // A break instruction used to jump to a label',
    '    BreakWhenTrue,          // A break instruction used to jump to a label if a condition evaluates to true',
    '    BreakWhenFalse,         // A break instruction used to jump to a label if a condition evaluates to false',
    '    Yield,                  // A completion instruction for the `yield` keyword',
    '    YieldStar,              // A completion instruction for the `yield*` keyword (not implemented, but reserved for future use)',
    '    Return,                 // A completion instruction for the `return` keyword',
    '    Throw,                  // A completion instruction for the `throw` keyword',
    '    Endfinally,              // Marks the end of a `finally` block',
    '}',
];

const alias = [
    'type OperationArguments = [Label] | [Label, Expression] | [Statement] | [Expression | undefined] | [Expression, Expression];',
    'type OperationArguments = { readonly opcode: OpCode.Statement; readonly args: readonly [Statement]; } | { readonly opcode: OpCode.Assign; readonly args: readonly [Expression, Expression]; } | { readonly opcode: OpCode.Break; readonly args: readonly [Label]; } | { readonly opcode: OpCode.BreakWhenTrue; readonly args: readonly [Label, Expression]; } | { readonly opcode: OpCode.BreakWhenFalse; readonly args: readonly [Label, Expression]; } | { readonly opcode: OpCode.Yield; readonly args: readonly [Expression | undefined]; } | { readonly opcode: OpCode.YieldStar; readonly args: readonly [Expression | undefined]; } | { readonly opcode: OpCode.Return; readonly args: readonly [Expression | undefined]; } | { readonly opcode: OpCode.Throw; readonly args: readonly [Expression]; };',
];

const arrays = [
    'let operations: OpCode[] | undefined;',
    'let operationArguments: (OperationArguments | undefined)[] | undefined;',
    'let operationLocations: (TextRange | undefined)[] | undefined;',
];

const signatures = [
    ['emitYieldStar', 'function emitYieldStar(expression?: Expression, location?: TextRange): void'],
    ['emitYield', 'function emitYield(expression?: Expression, location?: TextRange): void'],
    ['emitReturn', 'function emitReturn(expression?: Expression, location?: TextRange): void'],
    ['emitThrow', 'function emitThrow(expression: Expression, location?: TextRange): void'],
];

const iteratorText = [
    'iterator = (getEmitFlags(node.expression!) & EmitFlags.Iterator) === 0',
    '                ? setTextRange(emitHelpers().createValuesHelper(expression!), node)',
    '                : expression',
];

const guards = [
    [
        'emitWorker',
        [
            'function emitWorker(code: OpCode, args?: OperationArguments, location?: TextRange): void {',
            '        if (operations === undefined) {',
            '            operations = [];',
            '            operationArguments = [];',
            '            operationLocations = [];',
            '        }',
            '',
            '        if (labelOffsets === undefined) {',
            '            // mark entry point',
            '            markLabel(defineLabel());',
            '        }',
            '',
            '        const operationIndex = operations.length;',
            '        operations[operationIndex] = code;',
            '        operationArguments![operationIndex] = args;',
            '        operationLocations![operationIndex] = location;',
            '    }',
        ],
    ],
    [
        'writeOperation',
        [
            'function writeOperation(operationIndex: number): void {',
            '        tryEnterLabel(operationIndex);',
            '        tryEnterOrLeaveBlock(operationIndex);',
            '',
            '        // early termination, nothing else to process in this label',
            '        if (lastOperationWasAbrupt) {',
            '            return;',
            '        }',
            '',
            '        lastOperationWasAbrupt = false;',
            '        lastOperationWasCompletion = false;',
            '',
            '        const opcode = operations![operationIndex];',
            '        if (opcode === OpCode.Nop) {',
            '            return;',
            '        }',
            '        else if (opcode === OpCode.Endfinally) {',
            '            return writeEndfinally();',
            '        }',
            '',
            '        const args = operationArguments![operationIndex]!;',
            '        if (opcode === OpCode.Statement) {',
            '            return writeStatement(args[0] as Statement);',
            '        }',
            '',
            '        const location = operationLocations![operationIndex];',
            '        switch (opcode) {',
            '            case OpCode.Assign:',
            '                return writeAssign(args[0] as Expression, args[1] as Expression, location);',
            '            case OpCode.Break:',
            '                const breakLabel = args[0];',
            '                Debug.assert(typeof breakLabel === "number");',
            '                return writeBreak(breakLabel, location);',
            '            case OpCode.BreakWhenTrue:',
            '                const breakWhenTrueLabel = args[0];',
            '                Debug.assert(typeof breakWhenTrueLabel === "number");',
            '                return writeBreakWhenTrue(breakWhenTrueLabel, args[1] as Expression, location);',
            '            case OpCode.BreakWhenFalse:',
            '                const breakWhenFalseLabel = args[0];',
            '                Debug.assert(typeof breakWhenFalseLabel === "number");',
            '                return writeBreakWhenFalse(breakWhenFalseLabel, args[1] as Expression, location);',
            '            case OpCode.Yield:',
            '                return writeYield(args[0] as Expression, location);',
            '            case OpCode.YieldStar:',
            '                return writeYieldStar(args[0] as Expression, location);',
            '            case OpCode.Return:',
            '                return writeReturn(args[0] as Expression, location);',
            '            case OpCode.Throw:',
            '                return writeThrow(args[0] as Expression, location);',
            '        }',
            '    }',
        ],
    ],
    [
        'writeYield',
        [
            'function writeYield(expression: Expression, operationLocation: Readonly<TextRange> | undefined): void {',
            '        lastOperationWasAbrupt = true;',
            '        writeStatement(',
            '            setEmitFlags(',
            '                setTextRange(',
            '                    factory.createReturnStatement(',
            '                        factory.createArrayLiteralExpression(',
            '                            expression',
            '                                ? [createInstruction(Instruction.Yield), expression]',
            '                                : [createInstruction(Instruction.Yield)],',
            '                        ),',
            '                    ),',
            '                    operationLocation,',
            '                ),',
            '                EmitFlags.NoTokenSourceMaps,',
            '            ),',
            '        );',
            '    }',
        ],
    ],
    [
        'writeReturn',
        [
            'function writeReturn(expression: Expression | undefined, operationLocation: Readonly<TextRange> | undefined): void {',
            '        lastOperationWasAbrupt = true;',
            '        lastOperationWasCompletion = true;',
            '        writeStatement(',
            '            setEmitFlags(',
            '                setTextRange(',
            '                    factory.createReturnStatement(',
            '                        factory.createArrayLiteralExpression(',
            '                            expression',
            '                                ? [createInstruction(Instruction.Return), expression]',
            '                                : [createInstruction(Instruction.Return)],',
            '                        ),',
            '                    ),',
            '                    operationLocation,',
            '                ),',
            '                EmitFlags.NoTokenSourceMaps,',
            '            ),',
            '        );',
            '    }',
        ],
    ],
];

const producers = [
    [
        'visitCommaExpression.visit',
        'emitWorker(OpCode.Statement, [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))])',
        'emitWorker(OpCode.Statement, { opcode: OpCode.Statement, args: [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))] })',
    ],
    [
        'visitCommaListExpression',
        'emitWorker(OpCode.Statement, [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))])',
        'emitWorker(OpCode.Statement, { opcode: OpCode.Statement, args: [factory.createExpressionStatement(factory.inlineExpressions(pendingExpressions))] })',
    ],
    ['emitNop', 'emitWorker(OpCode.Nop)', 'emitWorker(OpCode.Nop)'],
    [
        'emitStatement',
        'emitWorker(OpCode.Statement, [node])',
        'emitWorker(OpCode.Statement, { opcode: OpCode.Statement, args: [node] })',
    ],
    [
        'emitAssignment',
        'emitWorker(OpCode.Assign, [left, right], location)',
        'emitWorker(OpCode.Assign, { opcode: OpCode.Assign, args: [left, right] }, location)',
    ],
    [
        'emitBreak',
        'emitWorker(OpCode.Break, [label], location)',
        'emitWorker(OpCode.Break, { opcode: OpCode.Break, args: [label] }, location)',
    ],
    [
        'emitBreakWhenTrue',
        'emitWorker(OpCode.BreakWhenTrue, [label, condition], location)',
        'emitWorker(OpCode.BreakWhenTrue, { opcode: OpCode.BreakWhenTrue, args: [label, condition] }, location)',
    ],
    [
        'emitBreakWhenFalse',
        'emitWorker(OpCode.BreakWhenFalse, [label, condition], location)',
        'emitWorker(OpCode.BreakWhenFalse, { opcode: OpCode.BreakWhenFalse, args: [label, condition] }, location)',
    ],
    [
        'emitYieldStar',
        'emitWorker(OpCode.YieldStar, [expression], location)',
        'emitWorker(OpCode.YieldStar, { opcode: OpCode.YieldStar, args: [expression] }, location)',
    ],
    [
        'emitYield',
        'emitWorker(OpCode.Yield, [expression], location)',
        'emitWorker(OpCode.Yield, { opcode: OpCode.Yield, args: [expression] }, location)',
    ],
    [
        'emitReturn',
        'emitWorker(OpCode.Return, [expression], location)',
        'emitWorker(OpCode.Return, { opcode: OpCode.Return, args: [expression] }, location)',
    ],
    [
        'emitThrow',
        'emitWorker(OpCode.Throw, [expression], location)',
        'emitWorker(OpCode.Throw, { opcode: OpCode.Throw, args: [expression] }, location)',
    ],
    ['emitEndfinally', 'emitWorker(OpCode.Endfinally)', 'emitWorker(OpCode.Endfinally)'],
];

const decoderEdits = [
    [
        'VariableStatement',
        'const args = operationArguments![operationIndex]!;',
        'const { opcode: code, args } = operationArguments![operationIndex]!;',
    ],
    ['BinaryExpression', 'opcode === OpCode.Statement', 'code === OpCode.Statement'],
    ['Identifier', 'opcode', 'code'],
    ['ReturnStatement', 'return writeStatement(args[0] as Statement);', 'return writeStatement(args[0]);'],
    [
        'ReturnStatement',
        'return writeAssign(args[0] as Expression, args[1] as Expression, location);',
        'return writeAssign(args[0], args[1] as Expression, location);',
    ],
    ['ReturnStatement', 'return writeYield(args[0] as Expression, location);', 'return writeYield(args[0], location);'],
    [
        'ReturnStatement',
        'return writeReturn(args[0] as Expression, location);',
        'return writeReturn(args[0], location);',
    ],
    ['ReturnStatement', 'return writeThrow(args[0] as Expression, location);', 'return writeThrow(args[0], location);'],
];

function find(root, matches) {
    const result = [];
    function visit(node) {
        if(matches(node)) result.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return result;
}

function one(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}

function splice(text, edits) {
    for(const { start, end, replacement } of edits.sort((a, b) => b.start - a.start)) {
        text = text.slice(0, start) + replacement + text.slice(end);
    }
    return text;
}

function checkWorkerBindings(source, calls, worker) {
    // The checker walks TypeScript's value scopes, including hoisted and
    // destructured bindings. This check needs only the file being edited.
    const options = { noLib: true, noResolve: true };
    const host = ts.createCompilerHost(options);
    host.getSourceFile = (name) => (name === source.fileName ? source : undefined);
    const checker = ts.createProgram([source.fileName], options, host).getTypeChecker();
    const line = (node) => source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1;
    for(const call of calls) {
        assert(ts.isIdentifier(call.expression), 'expected an emitWorker identifier');
        const symbol = checker.getSymbolAtLocation(call.expression);
        const declarations = symbol?.declarations || [];
        const shadow = declarations.find((declaration) => declaration !== worker);
        if(shadow) {
            const declaration = ts.isBindingElement(shadow) ? shadow.name : shadow.name || shadow;
            throw Error(
                `emitWorker call at line ${line(call)} resolves to shadowing ${ts.SyntaxKind[shadow.kind]} ${declaration.getText(source)} at line ${line(shadow)}`,
            );
        }
        assert(
            declarations.includes(worker),
            `emitWorker call at line ${line(call)} does not resolve to the guarded worker`,
        );
    }
}

function inspect(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'invalid generator source');
    const show = (node) => node.getText(source).replace(/\r\n/g, '\n');
    const exact = (node, expected, label) => assert(show(node) === expected, label);
    const top = (predicate, name) =>
        one(
            source.statements.filter((n) => predicate(n) && n.name?.text === name),
            name,
        );
    const generator = top(ts.isFunctionDeclaration, 'transformGenerators');
    const direct = (name) =>
        one(
            generator.body.statements.filter((n) => ts.isFunctionDeclaration(n) && n.name?.text === name),
            name,
        );
    const edits = [];
    function edit(node, before, after, label) {
        assert(!before.includes('\n') && !after.includes('\n'), 'edit must stay on one line');
        const current = show(node);
        assert(current === before || current === after, label);
        edits.push({ start: node.getStart(source), end: node.end, before, after, current });
    }

    exact(top(ts.isEnumDeclaration, 'OpCode'), enumText.join('\n'), 'OpCode drift');
    edit(top(ts.isTypeAliasDeclaration, 'OperationArguments'), ...alias, 'OperationArguments drift');
    for(const expected of arrays) {
        const name = expected.split(' ')[1].split(':')[0];
        const declaration = one(
            generator.body.statements.filter(
                (n) =>
                    ts.isVariableStatement(n) &&
                    n.declarationList.declarations.some((d) => d.name.getText(source) === name),
            ),
            name,
        );
        exact(declaration, expected, name + ' drift');
    }
    for(const [name, expected] of signatures) {
        const node = direct(name);
        assert(
            node.body && text.slice(node.getStart(source), node.body.getStart(source)).trimEnd() === expected,
            name + ' signature drift',
        );
    }
    const iterator = one(
        find(
            direct('visitYieldExpression'),
            (n) => ts.isVariableDeclaration(n) && n.name.getText(source) === 'iterator',
        ),
        'visitYieldExpression iterator',
    );
    exact(iterator, iteratorText.join('\n'), 'iterator drift');

    const calls = find(source, (n) => ts.isCallExpression(n) && show(n.expression) === 'emitWorker');
    assert.equal(calls.length, producers.length, 'expected thirteen emitWorker calls');
    checkWorkerBindings(source, calls, direct('emitWorker'));
    for(const [owner, before, after] of producers) {
        const call = one(
            calls.filter((n) => {
                const names = [];
                for(let current = n.parent; current && current !== source; current = current.parent) {
                    if(ts.isFunctionDeclaration(current)) names.unshift(current.name?.text);
                }
                return names.join('.') === 'transformGenerators.' + owner;
            }),
            'emitWorker owner ' + owner,
        );
        if(before === after) exact(call, before, owner + ' producer drift');
        else edit(call, before, after, owner + ' producer drift');
    }

    const decoder = direct('writeOperation');
    for(const [kind, before, after] of decoderEdits) {
        const node = one(
            find(decoder, (n) => {
                if(n.kind !== ts.SyntaxKind[kind]) return false;
                if(kind === 'Identifier') return ts.isSwitchStatement(n.parent) && n.parent.expression === n;
                return show(n) === before || show(n) === after;
            }),
            'writeOperation drift: ' + before,
        );
        edit(node, before, after, 'writeOperation drift: ' + before);
    }
    const yieldWriter = direct('writeYield');
    edit(yieldWriter.parameters[0].type, 'Expression', 'Expression | undefined', 'writeYield signature drift');

    for(const [name, expected] of guards) {
        const node = direct(name);
        const start = node.getStart(source);
        const original = splice(
            node.getText(source),
            edits
                .filter((e) => e.start >= start && e.end <= node.end)
                .map((e) => ({ start: e.start - start, end: e.end - start, replacement: e.before })),
        );
        assert(original.replace(/\r\n/g, '\n') === expected.join('\n'), name + ' body drift');
    }
    const count = edits.filter((e) => e.current === e.before).length;
    assert(count === 0 || count === edits.length, 'partially adapted operation records');
    return count ? edits : [];
}

function plan(text) {
    assert.equal(ts.version, '6.0.3', 'expected TypeScript 6.0.3');
    const edits = inspect(text);
    if(!edits.length) return text;
    const after = splice(
        text,
        edits.map((e) => ({ ...e, replacement: e.after })),
    );
    assert.equal(inspect(after).length, 0, 'operation records did not replay');
    return after;
}

module.exports = { file, plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    const filePath = path.resolve(process.argv[2], file);
    const before = fs.readFileSync(filePath, 'utf8');
    const after = plan(before);
    if(before !== after) {
        assert.equal(fs.readFileSync(filePath, 'utf8'), before, 'source changed during planning');
        fs.writeFileSync(filePath, after);
    }
    console.log(JSON.stringify({ files: Number(before !== after) }));
}
