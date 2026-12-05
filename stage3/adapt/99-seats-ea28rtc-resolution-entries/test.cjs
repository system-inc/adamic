'use strict';
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan } = require('./adapt.cjs');

const file = 'src/compiler/checker.ts';
const ref = 'refs/stage3/99-seats-ea28rtc-resolution-entries';
const edits = [
    [2352, 'var resolutionTargets: TypeSystemEntity[] = [];', 'var resolutionTargets: TypeResolutionEntry[] = [];'],
    [
        2354,
        'var resolutionPropertyNames: TypeSystemPropertyName[] = [];',
        'type TypeResolutionEntry = { readonly target: Symbol; readonly propertyName: TypeSystemPropertyName.Type; } | { readonly target: InterfaceType; readonly propertyName: TypeSystemPropertyName.ResolvedBaseConstructorType; } | { readonly target: Symbol; readonly propertyName: TypeSystemPropertyName.DeclaredType; } | { readonly target: Signature; readonly propertyName: TypeSystemPropertyName.ResolvedReturnType; } | { readonly target: Type; readonly propertyName: TypeSystemPropertyName.ImmediateBaseConstraint; } | { readonly target: Omit<TypeReference, "target"> & { readonly target: GenericType; }; readonly propertyName: TypeSystemPropertyName.ResolvedTypeArguments; } | { readonly target: InterfaceType; readonly propertyName: TypeSystemPropertyName.ResolvedBaseTypes; } | { readonly target: Symbol; readonly propertyName: TypeSystemPropertyName.WriteType; } | { readonly target: ParameterDeclaration; readonly propertyName: TypeSystemPropertyName.ParameterInitializerContainsUndefined; };',
    ],
    [
        11497,
        'function pushTypeResolution(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): boolean {',
        'function pushTypeResolution(entry: TypeResolutionEntry): boolean {',
    ],
    [
        11498,
        'const resolutionCycleStartIndex = findResolutionCycleStartIndex(target, propertyName);',
        'const resolutionCycleStartIndex = findResolutionCycleStartIndex(entry.target, entry.propertyName);',
    ],
    [11507, 'resolutionTargets.push(target);', 'resolutionTargets.push(entry);'],
    [11509, 'resolutionPropertyNames.push(propertyName);', ''],
    [
        11515,
        'if (resolutionTargetHasProperty(resolutionTargets[i]!, resolutionPropertyNames[i]!)) {',
        'const entry = resolutionTargets[i]!; if (resolutionTargetHasProperty(entry)) {',
    ],
    [
        11518,
        'if (resolutionTargets[i] === target && resolutionPropertyNames[i] === propertyName) {',
        'if (entry.target === target && entry.propertyName === propertyName) {',
    ],
    [
        11525,
        'function resolutionTargetHasProperty(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): boolean {',
        'function resolutionTargetHasProperty(entry: TypeResolutionEntry): boolean {',
    ],
    [11526, 'switch (propertyName) {', 'const { propertyName } = entry; switch (propertyName) {'],
    [11528, 'return !!getSymbolLinks(target as Symbol).type;', 'return !!getSymbolLinks(entry.target).type;'],
    [
        11530,
        'return !!getSymbolLinks(target as Symbol).declaredType;',
        'return !!getSymbolLinks(entry.target).declaredType;',
    ],
    [
        11532,
        'return !!(target as InterfaceType).resolvedBaseConstructorType;',
        'return !!entry.target.resolvedBaseConstructorType;',
    ],
    [11534, 'return !!(target as Signature).resolvedReturnType;', 'return !!entry.target.resolvedReturnType;'],
    [11536, 'return !!(target as Type).immediateBaseConstraint;', 'return !!entry.target.immediateBaseConstraint;'],
    [
        11538,
        'return !!(target as TypeReference).resolvedTypeArguments;',
        'return !!entry.target.resolvedTypeArguments;',
    ],
    [11540, 'return !!(target as InterfaceType).baseTypesResolved;', 'return !!entry.target.baseTypesResolved;'],
    [11542, 'return !!getSymbolLinks(target as Symbol).writeType;', 'return !!getSymbolLinks(entry.target).writeType;'],
    [
        11544,
        'return getNodeLinks(target as ParameterDeclaration).parameterInitializerContainsUndefined !== undefined;',
        'return getNodeLinks(entry.target).parameterInitializerContainsUndefined !== undefined;',
    ],
    [11555, 'resolutionPropertyNames.pop();', ''],
    [
        12602,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.Type)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })) {',
    ],
    [
        12719,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.Type)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })) {',
    ],
    [
        12769,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.WriteType)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.WriteType })) {',
    ],
    [
        12828,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.Type)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })) {',
    ],
    [
        12857,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.Type)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })) {',
    ],
    [
        13224,
        'if (!pushTypeResolution(type, TypeSystemPropertyName.ResolvedBaseConstructorType)) {',
        'if (!pushTypeResolution({ target: type, propertyName: TypeSystemPropertyName.ResolvedBaseConstructorType })) {',
    ],
    [
        13294,
        'if (pushTypeResolution(type, TypeSystemPropertyName.ResolvedBaseTypes)) {',
        'if (pushTypeResolution({ target: type, propertyName: TypeSystemPropertyName.ResolvedBaseTypes })) {',
    ],
    [
        13515,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.DeclaredType)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.DeclaredType })) {',
    ],
    [
        14900,
        'if (!pushTypeResolution(symbol, TypeSystemPropertyName.Type)) {',
        'if (!pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })) {',
    ],
    [
        15341,
        'if (!pushTypeResolution(t, TypeSystemPropertyName.ImmediateBaseConstraint)) {',
        'if (!pushTypeResolution({ target: t, propertyName: TypeSystemPropertyName.ImmediateBaseConstraint })) {',
    ],
    [
        16485,
        'if (!pushTypeResolution(signature, TypeSystemPropertyName.ResolvedReturnType)) {',
        'if (!pushTypeResolution({ target: signature, propertyName: TypeSystemPropertyName.ResolvedReturnType })) {',
    ],
    [
        16970,
        'if (!pushTypeResolution(type, TypeSystemPropertyName.ResolvedTypeArguments)) {',
        'if (!pushTypeResolution({ target: type, propertyName: TypeSystemPropertyName.ResolvedTypeArguments })) {',
    ],
    [
        30430,
        'if (!pushTypeResolution(declaration, TypeSystemPropertyName.ParameterInitializerContainsUndefined)) {',
        'if (!pushTypeResolution({ target: declaration, propertyName: TypeSystemPropertyName.ParameterInitializerContainsUndefined })) {',
    ],
];

assert.equal(ts.version, '6.0.3');
assert.equal(typeof ts.Debug?.assertNever, 'function', 'stock TypeScript Debug.assertNever');
assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const read = (side) =>
    execFileSync('git', ['-C', process.argv[2], 'show', `${ref}-${side}:${file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = read('before');
const after = read('after');
const pass = (name) => console.log(`PASS ${name}`);
const split = (text) => text.split('\r\n');
const oldLines = split(before);
const newLines = split(after);

const expectedLines = [...oldLines];
for(const [line, , replacement] of edits) {
    const indent = oldLines[line - 1].match(/^\s*/)[0];
    expectedLines[line - 1] = replacement ? indent + replacement : '';
}

const compilerOptions = {
    target: ts.ScriptTarget.ES2020,
    module: ts.ModuleKind.CommonJS,
    preserveConstEnums: true,
};
const emit = (text) => ts.transpileModule(text, { compilerOptions }).outputText;
function nodesFor(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    const whole = [];
    function visit(n) {
        whole.push(n);
        ts.forEachChild(n, visit);
    }
    visit(source);
    return { whole, get: (n) => n.getText(source) };
}

function assemble(text, revised) {
    const { whole, get } = nodesFor(text);
    const functions = [
        'pushTypeResolution',
        'findResolutionCycleStartIndex',
        'resolutionTargetHasProperty',
        'popTypeResolution',
    ];
    const checker = whole.find((n) => ts.isFunctionDeclaration(n) && n.name?.text === 'createTypeChecker');
    const stack = [
        'resolutionTargets',
        'resolutionResults',
        revised ? 'TypeResolutionEntry' : 'resolutionPropertyNames',
        'resolutionStart',
    ];
    const definitions = [whole.find((n) => ts.isEnumDeclaration(n) && n.name.text === 'TypeSystemPropertyName')];
    for(const name of stack) {
        definitions.push(
            checker.body.statements.find(
                (n) =>
                    (ts.isVariableStatement(n) && n.declarationList.declarations[0].name.getText() === name) ||
                    (ts.isTypeAliasDeclaration(n) && n.name.text === name),
            ),
        );
    }
    for(const name of functions) {
        definitions.push(checker.body.statements.find((n) => ts.isFunctionDeclaration(n) && n.name?.text === name));
    }
    const has = get(definitions.at(-2));
    if(revised) assert.equal((has.match(/\btarget as\b/g) || []).length, 0, 'all nine casts erased');
    const calls = (name) => whole.filter((n) => ts.isCallExpression(n) && get(n.expression) === name);
    const pushSites = calls('pushTypeResolution').map(get);
    const queries = calls('findResolutionCycleStartIndex').slice(1).map(get);
    assert.equal(pushSites.length, 13);
    assert.equal(queries.length, 3);
    const callCode = (name, list) =>
        `const ${name} = [${list
            .map(
                (call) =>
                    `(symbol: any, type: any, t: any, signature: any, declaration: any, typeVariable: any) => ${call}`,
            )
            .join(',')}];`;
    return emit(
        definitions.map(get).join('\n') +
            '\n' +
            callCode('pushSites', pushSites) +
            '\n' +
            callCode('queries', queries) +
            '\n' +
            `({ names: TypeSystemPropertyName,
            push: (target: any, propertyName: any) => pushTypeResolution(${revised ? '{target, propertyName}' : 'target, propertyName'}),
            pop: popTypeResolution, results: () => resolutionResults.slice(),
            start: () => { resolutionStart = resolutionTargets.length; },
            pushSite: (index: number, value: any) => pushSites[index](value,value,value,value,value,value),
            query: (index: number, value: any) => queries[index](value,value,value,value,value,value) })`,
    );
}

function observations(js, scenario) {
    const log = [];
    const links = new WeakMap();
    const label = new WeakMap();
    const getLinks = (kind) => (target) => {
        log.push(`${kind} ${label.get(target)}`);
        return links.get(target);
    };
    const api = vm.runInNewContext(js, {
        exports: {},
        Debug: ts.Debug,
        getSymbolLinks: getLinks('symbol links'),
        getNodeLinks: getLinks('node links'),
    });
    function target(name, fields = {}, linked = {}) {
        const proxy = new Proxy(fields, {
            get(object, key, receiver) {
                log.push(`read ${name}.${String(key)}`);
                return Reflect.get(object, key, receiver);
            },
        });
        links.set(
            proxy,
            new Proxy(linked, {
                get(object, key, receiver) {
                    log.push(`read ${name}.links.${String(key)}`);
                    return Reflect.get(object, key, receiver);
                },
            }),
        );
        label.set(proxy, name);
        return proxy;
    }
    function step(operation, ...args) {
        let value;
        try {
            value = api[operation](...args);
            log.push(`${operation} -> ${String(value)}`);
        }
        catch(error) {
            log.push(`throws ${error.name}: ${error.message}`);
        }
        log.push(`results [${Array.from(api.results()).join(',')}]`);
        return value;
    }
    scenario({ target, step, names: api.names });
    return log;
}

const scenarios = [];
function scenario(name, run) {
    scenarios.push([name, run]);
}
scenario('filled-entry repeat', ({ target, step, names }) => {
    const x = target('s', {}, { type: {} });
    step('push', x, names.Type);
    assert.equal(step('push', x, names.Type), true);
    step('pop');
    step('pop');
});
scenario('cycle marks all results', ({ target, step, names }) => {
    const s = target('s'),
        t = target('t');
    step('push', s, names.Type);
    step('push', t, names.DeclaredType);
    assert.equal(step('push', s, names.Type), false);
    assert.equal(step('pop'), false);
    assert.equal(step('pop'), false);
});
scenario('same target two names', ({ target, step, names }) => {
    const x = target('s');
    step('push', x, names.Type);
    assert.equal(step('push', x, names.WriteType), true);
    step('pop');
    step('pop');
});
scenario('repeat below resolutionStart', ({ target, step, names }) => {
    const x = target('s');
    step('push', x, names.Type);
    step('start');
    assert.equal(step('push', x, names.Type), true);
    step('pop');
    step('pop');
});
const arms = [
    ['Type', 'type', true],
    ['DeclaredType', 'declaredType', true],
    ['ResolvedBaseConstructorType', 'resolvedBaseConstructorType', false],
    ['ResolvedReturnType', 'resolvedReturnType', false],
    ['ImmediateBaseConstraint', 'immediateBaseConstraint', false],
    ['ResolvedTypeArguments', 'resolvedTypeArguments', false],
    ['ResolvedBaseTypes', 'baseTypesResolved', false],
    ['WriteType', 'writeType', true],
    ['ParameterInitializerContainsUndefined', 'parameterInitializerContainsUndefined', true],
];
for(const [arm, field, linked] of arms) {
    for(const present of [false, true]) {
        scenario(`${arm} ${present ? 'present' : 'absent'}`, ({ target, step, names }) => {
            const fields = present ? { [field]: true } : {};
            const x = linked ? target(arm, {}, fields) : target(arm, fields);
            step('push', x, names[arm]);
            step('push', target('next'), names.Type);
            step('pop');
            step('pop');
        });
    }
}
for(const value of [false, true, undefined]) {
    scenario(`cached boolean ${String(value)}`, ({ target, step, names }) => {
        const x = target('parameter', {}, value === undefined ? {} : { parameterInitializerContainsUndefined: value });
        step('push', x, names.ParameterInitializerContainsUndefined);
        assert.equal(step('push', x, names.ParameterInitializerContainsUndefined), value !== undefined);
        step('pop');
        if(value !== undefined) step('pop');
    });
}
for(let i = 0; i < 13; i++) {
    scenario(`P${i + 1} producer`, ({ target, step }) => {
        const x = target(`P${i + 1}`);
        assert.equal(step('pushSite', i, x), true);
        assert.equal(step('pushSite', i, x), false);
        step('pop');
        step('pop');
    });
}
for(const [i, arm, field, linked] of [
    [0, 'ResolvedReturnType', 'resolvedReturnType', false],
    [1, 'ImmediateBaseConstraint', 'immediateBaseConstraint', false],
    [2, 'Type', 'type', true],
])
    for(const condition of ['match', 'other name', 'filled']) {
        scenario(`F${i + 1} ${condition}`, ({ target, step, names }) => {
            const fields = condition === 'filled' ? { [field]: true } : {};
            const x = linked ? target(arm, {}, fields) : target(arm, fields);
            step('push', x, names[condition === 'other name' ? 'WriteType' : arm]);
            step('query', i, x);
            step('pop');
        });
    }
scenario('throwing cache getter', ({ target, step, names }) => {
    const x = target('signature', {
        get resolvedReturnType() {
            throw new TypeError('cache getter');
        },
    });
    step('push', x, names.ResolvedReturnType);
    step('push', target('next'), names.Type);
});
scenario('tenth property name', ({ target, step, names }) => {
    step('push', target('invalid'), 9);
    step('push', target('next'), names.Type);
});

const stock = assemble(before, false);
const adapted = assemble(after, true);
const replay = assemble(plan(before), true);
function compare([name, run]) {
    const expected = observations(stock, run);
    assert.deepEqual(observations(adapted, run), expected, name);
    assert.deepEqual(observations(replay, run), expected, `${name} replay`);
    if(name === 'tenth property name') {
        console.log('stock: ' + expected.find((line) => line.startsWith('throws ')));
        console.log('adapted: ' + observations(adapted, run).find((line) => line.startsWith('throws ')));
    }
    pass(`output ${name}`);
}
compare(scenarios[0]);
for(const [line, old, replacement] of edits) {
    assert.equal(oldLines[line - 1].trim(), old, `before statement ${line}`);
    pass(`before statement ${line}`);
    if(line === 11515 || line === 11518) {
        assert.equal(newLines.filter((text) => text.trim() === replacement).length, 1, `after statement ${line}`);
    }
    else {
        assert.equal(newLines[line - 1].trim(), replacement, `after statement ${line}`);
    }
    pass(`after statement ${line}`);
}
assert.equal(newLines.length, oldLines.length, 'same line count');
assert(after === expectedLines.join('\r\n'), 'after equals before with the listed edits');
pass('byte-identical against independent edit list');
for(const scenario of scenarios.slice(1)) compare(scenario);
pass('nine cast expressions absent from the adapted decoder');
console.log('Each push builds an entry object and the stack holds entries instead of separate targets and names.');
console.log('Edited source lines: ' + edits.map(([line]) => line).join(', '));
assert(plan(before) === after, 'plan(before) matches snapshot');
pass('plan before');
assert(plan(after) === after, 'plan(after) is unchanged');
pass('plan after');
const oldJS = emit(before);
const newJS = emit(after);
assert(
    newJS !== oldJS && newJS === emit(expectedLines.join('\r\n')),
    'JavaScript only reflects authorized source edits',
);
pass('whole-file JavaScript only reflects listed source edits');

const beforeHas = nodesFor(before).whole.find(
    (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'resolutionTargetHasProperty',
);
const afterNode = nodesFor(after);
const currentHas = afterNode.whole.find(
    (n) => ts.isFunctionDeclaration(n) && n.name?.text === 'resolutionTargetHasProperty',
);
const refusals = [
    [
        'fourteenth push',
        before.replace(
            'var resolutionStart = 0;',
            'var resolutionStart = 0; pushTypeResolution(symbol, TypeSystemPropertyName.Type);',
        ),
        /pushTypeResolution call count/,
    ],
    [
        'wrong DeclaredType read',
        before.replace('getSymbolLinks(target as Symbol).declaredType', 'getSymbolLinks(target as Symbol).type'),
        /resolutionTargetHasProperty: statement drift/,
    ],
    [
        'extra TypeSystemEntity',
        before.replace('var resolutionStart = 0;', 'var resolutionStart = 0; let extra: TypeSystemEntity;'),
        /TypeSystemEntity reference count/,
    ],
    [
        'mixed adaptation',
        before.replace(beforeHas.getText(), afterNode.get(currentHas)),
        /resolutionTargetHasProperty: statement drift or mixed adaptation/,
    ],
    [
        'tenth member',
        before.replace(
            '    ParameterInitializerContainsUndefined,\r\n}',
            '    ParameterInitializerContainsUndefined,\r\n    Tenth,\r\n}',
        ),
        /TypeSystemPropertyName members drift/,
    ],
    [
        'P12 parameter',
        before.replace(
            'function getTypeArguments(type: Omit<TypeReference, "target"> & { readonly target: GenericType; })',
            'function getTypeArguments(type: TypeReference)',
        ),
        /P12 parameter drift/,
    ],
    [
        'upstream length statement',
        before.replace('const length = resolutionTargets.length;', 'const { length } = resolutionTargets;'),
        /pushTypeResolution: statement drift/,
    ],
    [
        'extra stack reference',
        before.replace('var resolutionStart = 0;', 'var resolutionStart = 0; resolutionTargets[0];'),
        /resolutionTargets reference count/,
    ],
];
for(const [name, input, diagnostic] of refusals) {
    assert(input !== before, `${name}: corruption did not find its fixture`);
    assert.throws(() => plan(input), diagnostic);
    pass(`refusal ${name}`);
}
