const fs = require('fs'),
    path = require('path'),
    ts = require(process.env.PREDICATES_TYPESCRIPT);
const root = path.join(path.resolve(process.argv[2]), 'src/compiler'),
    out = process.argv[3] ? path.resolve(process.argv[3]) : __dirname;
const defs = [];
function scan(d) {
    for(const e of fs.readdirSync(d, { withFileTypes: true })) {
        let f = path.join(d, e.name);
        if(e.isDirectory()) scan(f);
        else if(f.endsWith('.ts')) {
            let sf = ts.createSourceFile(f, fs.readFileSync(f, 'utf8'), 99, true);
            function w(n) {
                if(ts.isFunctionDeclaration(n))
                    defs.push({
                        name: n.name?.text,
                        file: path.relative(root, f),
                        line: sf.getLineAndCharacterOfPosition(n.getStart(sf)).line + 1,
                        text: n.getText(sf).replace(/\r\n/g, '\n'),
                        body: n.body,
                    });
                ts.forEachChild(n, w);
            }
            w(sf);
        }
    }
}
scan(root);
function get(file, name, body = true) {
    const d = defs.find((x) => x.file === file && x.name === name && !!x.body === body);
    if(!d) throw Error(file + ' ' + name);
    return d;
}
const nt = 'factory/nodeTests.ts';
const K = ts.SyntaxKind;
const kinds = [
    'Identifier',
    'StringLiteral',
    'NumericLiteral',
    'ModuleDeclaration',
    'VoidExpression',
    'PrefixUnaryExpression',
    'NoSubstitutionTemplateLiteral',
    'PlusToken',
    'MinusToken',
];
const support = `const SyntaxKind = { ${kinds.map((k) => `${k}: ${K[k]}`).join(', ')} } as const;
type Identifier = { readonly kind: typeof SyntaxKind.Identifier; readonly escapedText: string };
type StringLiteral = { readonly kind: typeof SyntaxKind.StringLiteral; readonly text: string };
type NumericLiteral = { readonly kind: typeof SyntaxKind.NumericLiteral; readonly text: string };
type NoSubstitutionTemplateLiteral = { readonly kind: typeof SyntaxKind.NoSubstitutionTemplateLiteral; readonly text: string };
type StringLiteralLike = StringLiteral | NoSubstitutionTemplateLiteral;
type ModuleDeclaration = { readonly kind: typeof SyntaxKind.ModuleDeclaration };
type VoidExpression = { readonly kind: typeof SyntaxKind.VoidExpression; readonly expression: NumericLiteral | Identifier };
type PrefixUnaryExpression = { readonly kind: typeof SyntaxKind.PrefixUnaryExpression; readonly operator: number; readonly operand: NumericLiteral | Identifier };
interface Node { readonly kind: number; }
type ModuleName = Identifier | StringLiteral;
type PropertyNameLiteral = Identifier | StringLiteralLike | NumericLiteral;
const identifier: Identifier = { kind: SyntaxKind.Identifier, escapedText: 'x' };
const literal: StringLiteral = { kind: SyntaxKind.StringLiteral, text: 'm' };
const numeric: NumericLiteral = { kind: SyntaxKind.NumericLiteral, text: '0' };
`;
const manifest = [];
function emit(file, functions, prelude, driver) {
    fs.writeFileSync(
        path.join(out, file),
        functions.map((x) => `// From TypeScript 6.0.3, src/compiler/${x.file}:${x.line}`).join('\n') +
            '\n// Census reason: a type predicate\n\n' +
            prelude +
            '\n' +
            functions.map((x) => x.text).join('\n\n') +
            '\n\n' +
            driver +
            '\n',
    );
    manifest.push({ file, tsc: functions.map((x) => `src/compiler/${x.file}:${x.line}`), reason: 'a type predicate' });
}
emit(
    '01_identifier.a',
    [get(nt, 'isIdentifier'), get(nt, 'isModuleDeclaration'), get('utilities.ts', 'isEffectiveModuleDeclaration')],
    support,
    `for (const node of [identifier, literal, { kind: SyntaxKind.ModuleDeclaration } as const]) console.log(String(isEffectiveModuleDeclaration(node)));`,
);
emit(
    '02_module_name.a',
    [get(nt, 'isIdentifier'), get(nt, 'isStringLiteral'), get('factory/utilities.ts', 'isModuleName')],
    support,
    `for (const node of [identifier, literal, numeric]) console.log(String(isModuleName(node)));`,
);
emit(
    '03_void_zero.a',
    [get(nt, 'isNumericLiteral'), get(nt, 'isVoidExpression'), get('utilities.ts', 'isVoidZero')],
    support,
    `const zero: VoidExpression = { kind: SyntaxKind.VoidExpression, expression: numeric };
const one: VoidExpression = { kind: SyntaxKind.VoidExpression, expression: { kind: SyntaxKind.NumericLiteral, text: '1' } };
console.log(String(isVoidZero(zero)));
console.log(String(isVoidZero(one)));
console.log(String(isVoidZero(identifier)));`,
);
emit(
    '04_literal_or.a',
    [
        get('utilitiesPublic.ts', 'isStringLiteralLike'),
        get(nt, 'isNumericLiteral'),
        get('utilities.ts', 'isStringOrNumericLiteralLike'),
    ],
    support + 'type FileReference = { readonly fileName: string };\n',
    `for (const node of [literal, numeric, identifier, { kind: SyntaxKind.NoSubstitutionTemplateLiteral, text: 's' } as const]) console.log(String(isStringOrNumericLiteralLike(node)));`,
);
emit(
    '05_kind_switch.a',
    [get('utilities.ts', 'isPropertyNameLiteral')],
    support,
    `for (const node of [identifier, literal, numeric, { kind: SyntaxKind.ModuleDeclaration } as const]) console.log(String(isPropertyNameLiteral(node)));`,
);
emit(
    '06_signed_numeric.a',
    [get(nt, 'isPrefixUnaryExpression'), get(nt, 'isNumericLiteral'), get('utilities.ts', 'isSignedNumericLiteral')],
    support,
    `for (const node of [{ kind: SyntaxKind.PrefixUnaryExpression, operator: SyntaxKind.MinusToken, operand: numeric } as const, { kind: SyntaxKind.PrefixUnaryExpression, operator: SyntaxKind.PlusToken, operand: identifier } as const, numeric]) console.log(String(isSignedNumericLiteral(node)));`,
);
emit(
    '07_typeof.a',
    [get('core.ts', 'isString'), get('program.ts', 'getTypeReferenceResolutionName')],
    `interface FileReference { readonly fileName: string; }\n`,
    `console.log(getTypeReferenceResolutionName('node'));\nconsole.log(getTypeReferenceResolutionName({ fileName: 'types.d.ts' }));`,
);
emit(
    '08_flags.a',
    [get('utilities.ts', 'isTransientSymbol')],
    `const SymbolFlags = { Transient: ${ts.SymbolFlags.Transient} } as const;\ninterface Symbol { readonly flags: number; }\ninterface TransientSymbol extends Symbol { readonly links: { readonly resolved: boolean }; }\n`,
    `console.log(String(isTransientSymbol({ flags: 0 })));\nconsole.log(String(isTransientSymbol({ flags: SymbolFlags.Transient })));`,
);
emit(
    '09_assert_defined.a',
    [get('debug.ts', 'assertIsDefined'), get('debug.ts', 'checkDefined')],
    `type AnyFunction = (...args: never[]) => unknown;\nfunction fail(message?: string, stackCrawlMark?: AnyFunction): never { throw new Error(message); }\n`,
    `console.log(checkDefined('present'));\nconsole.log(String(checkDefined(0)));\ntry { checkDefined(undefined, 'missing'); } catch (error) { if (error instanceof Error) console.log(error.message); }`,
);
emit(
    '10_nullish.a',
    [get('commandLineParser.ts', 'isNullOrUndefined')],
    '',
    `for (const value of [undefined, null, false, 0, '']) console.log(String(isNullOrUndefined(value)));`,
);
emit(
    '11_empty_assert.a',
    [get('debug.ts', 'type', false), get('debug.ts', 'type')],
    '',
    `const value: unknown = { flags: 0 };\ntype<{ links: string }>(value);\nconsole.log(String(value.links));`,
);
fs.writeFileSync(path.join(out, 'manifest.json'), JSON.stringify(manifest, null, 2) + '\n');
