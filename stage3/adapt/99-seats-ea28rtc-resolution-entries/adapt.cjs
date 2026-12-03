'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const file = 'src/compiler/checker.ts';

const entity = 'type TypeSystemEntity = Node | Symbol | Type | Signature;';
const propertyEnum =
    'const enum TypeSystemPropertyName {\n    Type,\n    ResolvedBaseConstructorType,\n    DeclaredType,\n    ResolvedReturnType,\n    ImmediateBaseConstraint,\n    ResolvedTypeArguments,\n    ResolvedBaseTypes,\n    WriteType,\n    ParameterInitializerContainsUndefined,\n}';
const declarations = [
    ['var resolutionTargets: TypeSystemEntity[] = [];', 'var resolutionTargets: TypeResolutionEntry[] = [];'],
    [
        'var resolutionPropertyNames: TypeSystemPropertyName[] = [];',
        'type TypeResolutionEntry = { readonly target: Symbol; readonly propertyName: TypeSystemPropertyName.Type; } | { readonly target: InterfaceType; readonly propertyName: TypeSystemPropertyName.ResolvedBaseConstructorType; } | { readonly target: Symbol; readonly propertyName: TypeSystemPropertyName.DeclaredType; } | { readonly target: Signature; readonly propertyName: TypeSystemPropertyName.ResolvedReturnType; } | { readonly target: Type; readonly propertyName: TypeSystemPropertyName.ImmediateBaseConstraint; } | { readonly target: Omit<TypeReference, "target"> & { readonly target: GenericType; }; readonly propertyName: TypeSystemPropertyName.ResolvedTypeArguments; } | { readonly target: InterfaceType; readonly propertyName: TypeSystemPropertyName.ResolvedBaseTypes; } | { readonly target: Symbol; readonly propertyName: TypeSystemPropertyName.WriteType; } | { readonly target: ParameterDeclaration; readonly propertyName: TypeSystemPropertyName.ParameterInitializerContainsUndefined; };',
    ],
];
const functions = {
    pushTypeResolution: [
        'function pushTypeResolution(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): boolean {\n        const resolutionCycleStartIndex = findResolutionCycleStartIndex(target, propertyName);\n        if (resolutionCycleStartIndex >= 0) {\n            // A cycle was found\n            const length = resolutionTargets.length;\n            for (let i = resolutionCycleStartIndex; i < length; i++) {\n                resolutionResults[i] = false;\n            }\n            return false;\n        }\n        resolutionTargets.push(target);\n        resolutionResults.push(/*items*/ true);\n        resolutionPropertyNames.push(propertyName);\n        return true;\n    }',
        [
            [
                'function pushTypeResolution(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): boolean {',
                'function pushTypeResolution(entry: TypeResolutionEntry): boolean {',
            ],
            [
                '        const resolutionCycleStartIndex = findResolutionCycleStartIndex(target, propertyName);',
                '        const resolutionCycleStartIndex = findResolutionCycleStartIndex(entry.target, entry.propertyName);',
            ],
            ['        resolutionTargets.push(target);', '        resolutionTargets.push(entry);'],
            ['        resolutionPropertyNames.push(propertyName);', ''],
        ],
    ],
    findResolutionCycleStartIndex: [
        'function findResolutionCycleStartIndex(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): number {\n        for (let i = resolutionTargets.length - 1; i >= resolutionStart; i--) {\n            if (resolutionTargetHasProperty(resolutionTargets[i]!, resolutionPropertyNames[i]!)) {\n                return -1;\n            }\n            if (resolutionTargets[i] === target && resolutionPropertyNames[i] === propertyName) {\n                return i;\n            }\n        }\n        return -1;\n    }',
        [
            [
                '            if (resolutionTargetHasProperty(resolutionTargets[i]!, resolutionPropertyNames[i]!)) {',
                '            const entry = resolutionTargets[i]!; if (resolutionTargetHasProperty(entry)) {',
            ],
            [
                '            if (resolutionTargets[i] === target && resolutionPropertyNames[i] === propertyName) {',
                '            if (entry.target === target && entry.propertyName === propertyName) {',
            ],
        ],
    ],
    resolutionTargetHasProperty: [
        'function resolutionTargetHasProperty(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): boolean {\n        switch (propertyName) {\n            case TypeSystemPropertyName.Type:\n                return !!getSymbolLinks(target as Symbol).type;\n            case TypeSystemPropertyName.DeclaredType:\n                return !!getSymbolLinks(target as Symbol).declaredType;\n            case TypeSystemPropertyName.ResolvedBaseConstructorType:\n                return !!(target as InterfaceType).resolvedBaseConstructorType;\n            case TypeSystemPropertyName.ResolvedReturnType:\n                return !!(target as Signature).resolvedReturnType;\n            case TypeSystemPropertyName.ImmediateBaseConstraint:\n                return !!(target as Type).immediateBaseConstraint;\n            case TypeSystemPropertyName.ResolvedTypeArguments:\n                return !!(target as TypeReference).resolvedTypeArguments;\n            case TypeSystemPropertyName.ResolvedBaseTypes:\n                return !!(target as InterfaceType).baseTypesResolved;\n            case TypeSystemPropertyName.WriteType:\n                return !!getSymbolLinks(target as Symbol).writeType;\n            case TypeSystemPropertyName.ParameterInitializerContainsUndefined:\n                return getNodeLinks(target as ParameterDeclaration).parameterInitializerContainsUndefined !== undefined;\n        }\n        return Debug.assertNever(propertyName);\n    }',
        [
            [
                'function resolutionTargetHasProperty(target: TypeSystemEntity, propertyName: TypeSystemPropertyName): boolean {',
                'function resolutionTargetHasProperty(entry: TypeResolutionEntry): boolean {',
            ],
            ['        switch (propertyName) {', '        const { propertyName } = entry; switch (propertyName) {'],
            [
                '                return !!getSymbolLinks(target as Symbol).type;',
                '                return !!getSymbolLinks(entry.target).type;',
            ],
            [
                '                return !!getSymbolLinks(target as Symbol).declaredType;',
                '                return !!getSymbolLinks(entry.target).declaredType;',
            ],
            [
                '                return !!(target as InterfaceType).resolvedBaseConstructorType;',
                '                return !!entry.target.resolvedBaseConstructorType;',
            ],
            [
                '                return !!(target as Signature).resolvedReturnType;',
                '                return !!entry.target.resolvedReturnType;',
            ],
            [
                '                return !!(target as Type).immediateBaseConstraint;',
                '                return !!entry.target.immediateBaseConstraint;',
            ],
            [
                '                return !!(target as TypeReference).resolvedTypeArguments;',
                '                return !!entry.target.resolvedTypeArguments;',
            ],
            [
                '                return !!(target as InterfaceType).baseTypesResolved;',
                '                return !!entry.target.baseTypesResolved;',
            ],
            [
                '                return !!getSymbolLinks(target as Symbol).writeType;',
                '                return !!getSymbolLinks(entry.target).writeType;',
            ],
            [
                '                return getNodeLinks(target as ParameterDeclaration).parameterInitializerContainsUndefined !== undefined;',
                '                return getNodeLinks(entry.target).parameterInitializerContainsUndefined !== undefined;',
            ],
        ],
    ],
    popTypeResolution: [
        'function popTypeResolution(): boolean {\n        resolutionTargets.pop();\n        resolutionPropertyNames.pop();\n        return resolutionResults.pop()!;\n    }',
        [['        resolutionPropertyNames.pop();', '']],
    ],
};
const pushes = [
    [
        'getTypeOfVariableOrParameterOrPropertyWorker',
        'pushTypeResolution(symbol, TypeSystemPropertyName.Type)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })',
    ],
    [
        'getTypeOfAccessors',
        'pushTypeResolution(symbol, TypeSystemPropertyName.Type)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })',
    ],
    [
        'getWriteTypeOfAccessors',
        'pushTypeResolution(symbol, TypeSystemPropertyName.WriteType)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.WriteType })',
    ],
    [
        'getTypeOfFuncClassEnumModuleWorker',
        'pushTypeResolution(symbol, TypeSystemPropertyName.Type)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })',
    ],
    [
        'getTypeOfAlias',
        'pushTypeResolution(symbol, TypeSystemPropertyName.Type)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })',
    ],
    [
        'getBaseConstructorTypeOfClass',
        'pushTypeResolution(type, TypeSystemPropertyName.ResolvedBaseConstructorType)',
        'pushTypeResolution({ target: type, propertyName: TypeSystemPropertyName.ResolvedBaseConstructorType })',
    ],
    [
        'getBaseTypes',
        'pushTypeResolution(type, TypeSystemPropertyName.ResolvedBaseTypes)',
        'pushTypeResolution({ target: type, propertyName: TypeSystemPropertyName.ResolvedBaseTypes })',
    ],
    [
        'getDeclaredTypeOfTypeAlias',
        'pushTypeResolution(symbol, TypeSystemPropertyName.DeclaredType)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.DeclaredType })',
    ],
    [
        'getTypeOfMappedSymbol',
        'pushTypeResolution(symbol, TypeSystemPropertyName.Type)',
        'pushTypeResolution({ target: symbol, propertyName: TypeSystemPropertyName.Type })',
    ],
    [
        'getImmediateBaseConstraint',
        'pushTypeResolution(t, TypeSystemPropertyName.ImmediateBaseConstraint)',
        'pushTypeResolution({ target: t, propertyName: TypeSystemPropertyName.ImmediateBaseConstraint })',
    ],
    [
        'getReturnTypeOfSignature',
        'pushTypeResolution(signature, TypeSystemPropertyName.ResolvedReturnType)',
        'pushTypeResolution({ target: signature, propertyName: TypeSystemPropertyName.ResolvedReturnType })',
    ],
    [
        'getTypeArguments',
        'pushTypeResolution(type, TypeSystemPropertyName.ResolvedTypeArguments)',
        'pushTypeResolution({ target: type, propertyName: TypeSystemPropertyName.ResolvedTypeArguments })',
    ],
    [
        'parameterInitializerContainsUndefined',
        'pushTypeResolution(declaration, TypeSystemPropertyName.ParameterInitializerContainsUndefined)',
        'pushTypeResolution({ target: declaration, propertyName: TypeSystemPropertyName.ParameterInitializerContainsUndefined })',
    ],
];
const queries = [
    [
        'pushTypeResolution',
        'findResolutionCycleStartIndex(target, propertyName)',
        'findResolutionCycleStartIndex(entry.target, entry.propertyName)',
    ],
    [
        'isResolvingReturnTypeOfSignature',
        'findResolutionCycleStartIndex(signature, TypeSystemPropertyName.ResolvedReturnType)',
        'findResolutionCycleStartIndex(signature, TypeSystemPropertyName.ResolvedReturnType)',
    ],
    [
        'instantiateConstituent',
        'findResolutionCycleStartIndex(typeVariable!, TypeSystemPropertyName.ImmediateBaseConstraint)',
        'findResolutionCycleStartIndex(typeVariable!, TypeSystemPropertyName.ImmediateBaseConstraint)',
    ],
    [
        'isCircularMappedProperty',
        'findResolutionCycleStartIndex(symbol, TypeSystemPropertyName.Type)',
        'findResolutionCycleStartIndex(symbol, TypeSystemPropertyName.Type)',
    ],
];
const referenceParameter = 'type: Omit<TypeReference, "target"> & { readonly target: GenericType; }';

function one(nodes, label) {
    assert.equal(nodes.length, 1, `expected one ${label}, found ${nodes.length}`);
    return nodes[0];
}

function plan(text) {
    assert.equal(ts.version, '6.0.3', 'stock TypeScript version');
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'invalid checker source');
    const get = (node) => node.getText(source);
    const top = source.statements;
    const owner = one(
        top.filter((n) => ts.isFunctionDeclaration(n) && n.name?.text === 'createTypeChecker'),
        'createTypeChecker',
    );
    const entityNode = one(
        top.filter((n) => ts.isTypeAliasDeclaration(n) && n.name.text === 'TypeSystemEntity'),
        'TypeSystemEntity',
    );
    const enumNode = one(
        top.filter((n) => ts.isEnumDeclaration(n) && n.name.text === 'TypeSystemPropertyName'),
        'TypeSystemPropertyName',
    );
    assert.equal(get(entityNode), entity, 'TypeSystemEntity declaration drift');
    const eol = text.includes('\r\n') ? '\r\n' : '\n';
    const physical = (value) => value.replaceAll('\n', eol);
    assert.equal(get(enumNode), physical(propertyEnum), 'TypeSystemPropertyName members drift');
    const nodes = [];
    function visit(node) {
        nodes.push(node);
        ts.forEachChild(node, visit);
    }
    visit(owner);
    const inOwner = owner.body.statements;
    const declaration = (name) =>
        one(
            inOwner.filter(
                (n) =>
                    ts.isVariableStatement(n) &&
                    n.declarationList.declarations.some((d) => d.name.getText(source) === name),
            ),
            name,
        );
    assert.equal(get(declaration('resolutionResults')), 'var resolutionResults: boolean[] = [];');
    assert.equal(get(declaration('resolutionStart')), 'var resolutionStart = 0;');
    const stack = declaration('resolutionTargets');
    const adapted = get(stack) === declarations[0][1];
    const edits = [];
    function pin(node, before, after, label) {
        assert.equal(get(node), adapted ? after : before, label);
        if(!adapted && before !== after) edits.push([node.getStart(source), node.end, after]);
    }
    pin(stack, ...declarations[0], 'resolutionTargets declaration');
    const names = adapted
        ? one(
              inOwner.filter((n) => ts.isTypeAliasDeclaration(n) && n.name.text === 'TypeResolutionEntry'),
              'TypeResolutionEntry',
          )
        : declaration('resolutionPropertyNames');
    pin(names, ...declarations[1], 'resolutionPropertyNames / TypeResolutionEntry declaration');
    const fn = (name) =>
        one(
            nodes.filter((n) => ts.isFunctionDeclaration(n) && n.name?.text === name),
            name,
        );
    const enclosing = (node) => {
        let current = node.parent;
        while(current && !ts.isFunctionDeclaration(current)) current = current.parent;
        return current?.name?.text;
    };
    for(const [name, [before, replacements]] of Object.entries(functions)) {
        const functionNode = fn(name);
        assert.equal(functionNode.parent, owner.body, `${name} is not a direct checker local`);
        let after = before;
        for(const [original, replacement] of replacements) {
            assert.equal(after.split(original).length, 2, `${name}: ambiguous statement pin`);
            after = after.replace(original, () => replacement);
        }
        assert(
            get(functionNode) === physical(adapted ? after : before),
            `${name}: statement drift or mixed adaptation`,
        );
        if(!adapted) {
            const start = functionNode.getStart(source);
            for(const [original, replacement] of replacements) {
                // Locate only inside the AST-selected, exactly matched function.
                const offset = get(functionNode).indexOf(original);
                assert(offset >= 0, `${name}: missing statement`);
                edits.push([start + offset, start + offset + original.length, replacement]);
            }
        }
    }
    const calls = (name) => nodes.filter((n) => ts.isCallExpression(n) && n.expression.getText(source) === name);
    const push = calls('pushTypeResolution');
    const query = calls('findResolutionCycleStartIndex');
    assert.equal(push.length, pushes.length, 'pushTypeResolution call count');
    assert.equal(query.length, queries.length, 'findResolutionCycleStartIndex call count');
    for(const [ownerName, before, after] of pushes) {
        const call = one(
            push.filter((n) => enclosing(n) === ownerName),
            `${ownerName} push`,
        );
        pin(call, before, after, `${ownerName}: push arguments`);
    }
    for(const [ownerName, before, after] of queries) {
        const call = one(
            query.filter((n) => enclosing(n) === ownerName),
            `${ownerName} query`,
        );
        assert.equal(get(call), adapted ? after : before, `${ownerName}: query arguments`);
    }
    assert.equal(get(fn('getTypeArguments').parameters[0]), referenceParameter, 'P12 parameter drift');

    const counts = new Map();
    function count(node) {
        if(ts.isIdentifier(node)) counts.set(node.text, (counts.get(node.text) || 0) + 1);
        ts.forEachChild(node, count);
    }
    count(source);
    for(const [name, expected] of [
        ['TypeSystemEntity', adapted ? 2 : 5],
        ['resolutionPropertyNames', adapted ? 0 : 5],
        ['resolutionTargets', adapted ? 8 : 9],
    ])
        assert.equal(counts.get(name) || 0, expected, `${name} reference count`);

    const lengthReaders = nodes.filter(
        (n) => ts.isBinaryExpression(n) && get(n) === 'resolutionStart = resolutionTargets.length',
    );
    assert.deepEqual(
        lengthReaders.map(enclosing).sort(),
        ['getResolvedSignature', 'getVariancesWorker'],
        'resolutionStart length readers',
    );
    let output = text;
    for(const [start, end, replacement] of edits.sort((a, b) => b[0] - a[0])) {
        output = output.slice(0, start) + replacement + output.slice(end);
    }
    return output;
}

module.exports = { file, plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    const target = path.join(process.argv[2], file);
    const text = fs.readFileSync(target, 'utf8');
    const output = plan(text);
    if(output !== text) {
        assert.equal(plan(output), output, 'adapter output must replay without changes');
        assert(fs.readFileSync(target, 'utf8') === text, 'source changed during planning');
        fs.writeFileSync(target, output);
    }
    console.log(JSON.stringify({ files: Number(output !== text), javascriptChanging: output !== text }));
}
