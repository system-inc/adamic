'use strict';
// node test.cjs TREE: TREE is a tree adamic/language/apply.sh wrote. The test reads this adaptation's own snapshots of
// src/compiler/checker.ts, its -before and -after refs, never the final tree, since a later adapter may edit checker.ts
// elsewhere. Each check prints `--- PASS: <name>` or `--- FAIL: <name> (<why>)`, and any failure exits 1.
//   TestTwoEditsInPlace: the -after getImplementsTypes holds the spread writer and the readonly local, the -before one
//     the push and the mutable local, and with both edits undone the -after file is the -before file byte for byte.
//   TestBothFormsAgree compiles getImplementsTypes with stock TypeScript's transpiler in both forms and drives each
//     with stubs of the four names it reads: the spread form, the -after owner as written, and the push form, the same
//     owner with its writer put back to the push, which TestTwoEditsInPlace holds to be the -before owner. Over a
//     class with no declarations, with no implements clause, with one, two and three implements types across merged
//     declarations, and with error types among them, both forms see the same stub calls with the same arguments,
//     return the same array, and leave everything they were handed reading the same, element for element.
//   TestNothingHoldsTheArray is why the two forms can't differ in tsc. A push and a spread differ only for a second
//     holder of the array between two of its writes, and getImplementsTypes makes none: the array is made inside the
//     call after the emptyArray check and leaves only by the return. In both forms no stub is handed it, nothing the
//     call was handed reaches it afterwards, emptyArray stays empty and is returned itself when nothing is
//     implemented, and a second call returns an array of its own.
//   TestImplementsTypesReplay runs adapt.cjs on the -before checker.ts and requires the -after bytes, and a second
//     run that changes nothing.
// A plant that gives the array a second holder turns TestBothFormsAgree red (test.mutants.md): the holder reads every
// type in the push form and the first alone in the spread form.
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/99-readonly-family3-implements-types';
const checkerFile = 'src/compiler/checker.ts';
const read = (side) =>
    execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${checkerFile}`], {
        encoding: 'utf8',
        maxBuffer: 64 * 1024 * 1024,
    });
const before = read('before'),
    after = read('after');

let failed = 0;
function check(name, body) {
    try {
        body();
        console.log(`--- PASS: ${name}`);
    }
    catch(error) {
        failed++;
        console.log(`--- FAIL: ${name} (${String(error?.message).split('\n').join(' | ')})`);
    }
}

// The texts each side holds, written here rather than read from the adapter.
const local = 'resolvedImplementsTypes';
const pushWriter = local + '.push(implementsType);';
const spreadWriter = local + ' = [...' + local + ', implementsType];';

function parse(text) {
    const source = ts.createSourceFile(checkerFile, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${checkerFile}: parse error`);
    return source;
}
function descendants(root, predicate) {
    const found = [];
    (function visit(node) {
        if(predicate(node)) found.push(node);
        ts.forEachChild(node, visit);
    })(root);
    return found;
}
function one(found, description) {
    assert.equal(found.length, 1, description);
    return found[0];
}
// The nodes of getImplementsTypes the adapter's two edits stand at: the local's binding, whose type is one, and the
// statement of the guard's unequal branch, the writer, which is the other.
function parts(source) {
    const owner = one(
        descendants(source, (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'getImplementsTypes'),
        'one getImplementsTypes',
    );
    assert(owner.body, 'getImplementsTypes has no body');
    const binding = one(
        descendants(
            owner.body,
            (node) => ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.name.text === local,
        ),
        'one binding of ' + local,
    );
    assert(binding.type && binding.initializer?.getText(source) === 'emptyArray', 'the local drifted');
    const guard = one(
        descendants(
            owner.body,
            (node) => ts.isIfStatement(node) && node.expression.getText(source) === local + ' === emptyArray',
        ),
        'one emptyArray guard',
    );
    const unequal = guard.elseStatement;
    assert(unequal && ts.isBlock(unequal) && unequal.statements.length === 1, 'the unequal branch drifted');
    return { owner, binding, writer: unequal.statements[0] };
}

let forms;
// The two forms, each a function of the stubs that returns getImplementsTypes compiled with those stubs in scope:
// the spread form, the -after owner, and the push form, that owner with its writer put back.
function bothForms() {
    if(forms) return forms;
    const source = parse(after);
    const adapted = parts(source);
    const start = adapted.owner.getStart(source);
    const spread = adapted.owner.getText(source);
    const push =
        spread.slice(0, adapted.writer.getStart(source) - start) +
        pushWriter +
        spread.slice(adapted.writer.end - start);
    const load = (text) => {
        const { outputText } = ts.transpileModule(text, { compilerOptions: { target: ts.ScriptTarget.ES2022 } });
        const make = new Function(
            'emptyArray',
            'getEffectiveImplementsTypeNodes',
            'getTypeFromTypeNode',
            'isErrorType',
            outputText + '\nreturn getImplementsTypes;',
        );
        return (stubs) =>
            make(stubs.emptyArray, stubs.getEffectiveImplementsTypeNodes, stubs.getTypeFromTypeNode, stubs.isErrorType);
    };
    forms = [
        ['the push form', load(push)],
        ['the spread form', load(spread)],
    ];
    return forms;
}

// A class's declarations, each the names of its implements types or undefined for none; `error` is an error type.
// undefined in place of the list is a symbol with no declarations.
const shapes = [
    ['no declarations', undefined],
    ['no implements clause', [undefined]],
    ['an empty implements clause', [[]]],
    ['one implements type', [['A']]],
    ['two implements types', [['A', 'B']]],
    ['an error type between two', [['A', 'error', 'B']]],
    ['an error type first', [['error', 'A', 'B']]],
    ['an error type alone', [['error']]],
    ['three across merged declarations', [['A'], undefined, ['B', 'C']]],
];

// A world is everything one call is handed, made fresh and each value named, so a value without a name is one the call
// made: the class's type, its symbol and declarations, each implements node and its type, the error type and
// emptyArray. Its stubs record each call with its arguments.
function world(shape) {
    const labels = new Map();
    const label = (value, name) => {
        labels.set(value, name);
        return value;
    };
    const emptyArray = label([], 'emptyArray');
    const errorType = label({ error: true }, 'errorType');
    const node = (name, index, position) =>
        label({ type: name === 'error' ? errorType : label({ name }, name) }, `node ${index}.${position}`);
    const declarations =
        shape &&
        label(
            shape.map((names, index) =>
                label(
                    {
                        implementsTypeNodes:
                            names &&
                            label(
                                names.map((name, position) => node(name, index, position)),
                                `nodes ${index}`,
                            ),
                    },
                    `declaration ${index}`,
                ),
            ),
            'declarations',
        );
    const type = label({ symbol: label({ declarations }, 'symbol') }, 'type');
    const calls = [];
    const stub =
        (name, answer) =>
        (...parameters) => {
            calls.push([name, parameters]);
            return answer(parameters[0]);
        };
    return {
        labels,
        emptyArray,
        type,
        calls,
        expected: (shape ?? []).flat().filter((name) => name !== undefined && name !== 'error'),
        stubs: {
            emptyArray,
            getEffectiveImplementsTypeNodes: stub(
                'getEffectiveImplementsTypeNodes',
                (declaration) => declaration.implementsTypeNodes,
            ),
            getTypeFromTypeNode: stub('getTypeFromTypeNode', (implementsNode) => implementsNode.type),
            isErrorType: stub('isErrorType', (implementsType) => implementsType === errorType),
        },
    };
}

// What a call left behind, as text: the type it was handed with everything reachable from it, each stub call with its
// arguments, the array it returned and emptyArray, each read after the call. A named value reads as its name and its
// contents, and a value the call made as `made <n>`, numbered in the order this reading meets them, so two forms read
// the same when each made value stands in the same places with the same contents.
function reading(handed, result) {
    const made = new Map();
    const seen = new Set();
    const nameOf = (value) => {
        if(handed.labels.has(value)) return handed.labels.get(value);
        if(!made.has(value)) made.set(value, `made ${made.size + 1}`);
        return made.get(value);
    };
    const of = (value) => {
        if(typeof value !== 'object' || value === null) return String(value);
        const name = nameOf(value);
        if(seen.has(value)) return name;
        seen.add(value);
        if(Array.isArray(value)) return `${name} [${value.map(of).join(', ')}]`;
        const fields = Object.keys(value)
            .sort()
            .map((key) => `${key}: ${of(value[key])}`);
        return `${name} {${fields.join(', ')}}`;
    };
    return [
        of(handed.type),
        ...handed.calls.map(([stub, parameters]) => `${stub}(${parameters.map(of).join(', ')})`),
        'returned ' + of(result),
        of(handed.emptyArray),
    ];
}

check('TestTwoEditsInPlace', () => {
    const adaptedSource = parse(after),
        originalSource = parse(before);
    const adapted = parts(adaptedSource),
        original = parts(originalSource);
    assert.equal(adapted.writer.getText(adaptedSource), spreadWriter, 'the -after writer');
    assert.equal(adapted.binding.type.getText(adaptedSource), 'readonly BaseType[]', "the -after local's type");
    assert.equal(original.writer.getText(originalSource), pushWriter, 'the -before writer');
    assert.equal(original.binding.type.getText(originalSource), 'BaseType[]', "the -before local's type");
    // The writer follows the binding, so it is put back first and the binding's place still holds.
    const undone = [
        [adapted.writer, pushWriter],
        [adapted.binding.type, 'BaseType[]'],
    ].reduce(
        (text, [node, restored]) => text.slice(0, node.getStart(adaptedSource)) + restored + text.slice(node.end),
        after,
    );
    assert(undone === before, 'with its two edits undone, the -after checker.ts is not the -before one');
});

check('TestBothFormsAgree', () => {
    for(const [name, shape] of shapes) {
        const readings = bothForms().map(([form, make]) => {
            const handed = world(shape);
            const result = make(handed.stubs)(handed.type);
            if(form === 'the push form') {
                assert.deepEqual(
                    result.map((type) => handed.labels.get(type)),
                    handed.expected,
                    `${name}: the push form returns its implements types`,
                );
            }
            return reading(handed, result);
        });
        assert.deepEqual(
            readings[1],
            readings[0],
            `${name}: the spread form leaves ${JSON.stringify(readings[1])}, ` +
                `the push form ${JSON.stringify(readings[0])}`,
        );
    }
});

check('TestNothingHoldsTheArray', () => {
    for(const [form, make] of bothForms()) {
        for(const [name, shape] of shapes) {
            const handed = world(shape);
            const getImplementsTypes = make(handed.stubs);
            const first = getImplementsTypes(handed.type),
                second = getImplementsTypes(handed.type);
            const where = `${form}, ${name}`;
            if(handed.expected.length === 0) {
                assert(
                    first === handed.emptyArray && second === handed.emptyArray,
                    `${where}: emptyArray not returned`,
                );
            }
            else {
                assert(Array.isArray(first) && !handed.labels.has(first), `${where}: returned no array of its own`);
                assert(first !== second, `${where}: a second call returned the first call's array`);
            }
            assert.equal(handed.emptyArray.length, 0, `${where}: emptyArray was written`);
            for(const [stub, parameters] of handed.calls) {
                for(const parameter of parameters) {
                    if(typeof parameter === 'object' && parameter !== null) {
                        assert(handed.labels.has(parameter), `${where}: ${stub} was handed a value the call made`);
                    }
                }
            }
            // Everything reachable from what the call was handed, read after both calls, is still only what it was
            // handed: a value the call made and left there is a second holder.
            const walk = (value, trail) => {
                if(typeof value !== 'object' || value === null) return;
                assert(handed.labels.has(value), `${where}: ${trail} holds a value the call made`);
                for(const key of Object.keys(value)) walk(value[key], `${trail}.${key}`);
            };
            walk(handed.type, 'type');
        }
    }
});

check('TestImplementsTypesReplay', () => {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-implements-types-'));
    try {
        const file = path.join(scratch, checkerFile);
        fs.mkdirSync(path.dirname(file), { recursive: true });
        fs.writeFileSync(file, before);
        const run = () =>
            execFileSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch], { encoding: 'utf8' });
        run();
        assert(fs.readFileSync(file, 'utf8') === after, 'the adapter on -before is not -after');
        const said = run();
        assert(fs.readFileSync(file, 'utf8') === after, 'a second run changes the file');
        assert.match(said, /already adapted/, 'a second run');
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
});

console.log(failed === 0 ? 'test.cjs: PASS' : `test.cjs: FAIL (${failed})`);
process.exit(failed === 0 ? 0 : 1);
