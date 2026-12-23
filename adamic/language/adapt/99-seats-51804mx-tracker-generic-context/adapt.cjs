'use strict';

const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const checker = 'src/compiler/checker.ts';
const expression = 'src/compiler/expressionToTypeNode.ts';
const types = 'src/compiler/types.ts';
const files = [checker, expression, types];
const sourceExtensions = ['.ts', '.tsx', '.mts', '.cts'];
const isSourceFile = file => sourceExtensions.includes(path.extname(file));
const contextName = 'SyntacticTypeNodeBuilderContext';
const resolverName = 'SyntacticTypeNodeBuilderResolver';
const builderName = 'SyntacticNodeBuilder';
const creatorName = 'createSyntacticTypeNodeBuilder';
const constraint = '<C extends SyntacticTypeNodeBuilderContext>';
const contextArgument = '<NodeBuilderContext>';

const importPin = '509e475382c679f39424a7787ecf83ba786df6b865ec6e5041f3839c311d6196';
const expressionImportPin = 'da1351417f5c1ffd5e7179c6d938bbd46e702d5be54c01fc33020ed43cafa27d';
// The creator's binding reaches checker.ts over two relative hops, which TypeScript's own resolver
// follows under the compiler's config.
const barrel = 'src/compiler/_namespaces/ts.ts';
const barrelSpecifier = './_namespaces/ts.js';
const creatorSpecifier = '../expressionToTypeNode.js';
const compilerConfig = 'src/compiler/tsconfig.json';
const inputFiles = [...files, barrel, compilerConfig, 'src/tsconfig-base.json'];
// A directory no tree has, so the resolver sees only the files it's handed.
const virtualRoot = '/tracker-generic-context/';

// Checker bindings measured on the adapter's before snapshot.
const checkerNames = {
    [creatorName]: { occurrences: 2, sites: ['import', 'factory call'] },
    createNodeBuilder: { occurrences: 2, sites: ['declaration', 'nodeBuilder initializer'] },
    nodeBuilder: { occurrences: 28, sites: ['declaration', 'plain receivers'] },
    syntacticBuilderResolver: { occurrences: 3, sites: ['declaration', 'return', 'factory argument'] },
    syntacticNodeBuilder: { occurrences: 12, sites: ['declaration', 'plain receivers'] },
    createTypeChecker: { occurrences: 1, sites: ['declaration'] },
    NodeBuilderContext: { declaration: 'interface' },
    [contextName]: { declaration: 'import' },
    [resolverName]: { declaration: 'import' },
    [builderName]: { declaration: 'absent' },
};
const typeDeclarationKinds = new Set([
    ts.SyntaxKind.InterfaceDeclaration, ts.SyntaxKind.TypeAliasDeclaration,
    ts.SyntaxKind.ClassDeclaration, ts.SyntaxKind.ClassExpression,
    ts.SyntaxKind.EnumDeclaration, ts.SyntaxKind.ModuleDeclaration,
    ts.SyntaxKind.TypeParameter, ts.SyntaxKind.ImportSpecifier,
    ts.SyntaxKind.ImportClause, ts.SyntaxKind.NamespaceImport, ts.SyntaxKind.ImportEqualsDeclaration,
]);

// Measured at the preceding adapter's after ref. Only the creator uses a digest.
const wholePins = {
    "cast in shouldRemoveDeclaration": {
        "file": "src/compiler/checker.ts",
        "text": "return !((context as NodeBuilderContext).internalFlags & InternalNodeBuilderFlags.AllowUnresolvedNames && isEntityNameExpression(node.name.expression) && checkComputedPropertyName(node.name).flags & TypeFlags.Any);"
    },
    "cast in createRecoveryBoundary": {
        "file": "src/compiler/checker.ts",
        "text": "return createRecoveryBoundary(context as NodeBuilderContext);"
    },
    "cast in serializeExistingTypeNode": {
        "file": "src/compiler/checker.ts",
        "text": "return serializeExistingTypeNode(context as NodeBuilderContext, typeNode, !!addUndefined);"
    },
    "cast in serializeReturnTypeForSignature": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "cast in serializeTypeOfExpression": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "cast in serializeTypeOfDeclaration": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "cast in serializeNameOfParameter": {
        "file": "src/compiler/checker.ts",
        "text": "return parameterToParameterDeclarationName(getSymbolOfDeclaration(parameter), parameter, context as NodeBuilderContext);"
    },
    "cast in serializeEntityName": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "cast in serializeTypeName": {
        "file": "src/compiler/checker.ts",
        "text": "return serializeTypeName(context as NodeBuilderContext, node, isTypeOf, typeArguments);"
    },
    "cast in getJsDocPropertyOverride": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "cast in enterNewScope": {
        "file": "src/compiler/checker.ts",
        "text": "return enterNewScope(context as NodeBuilderContext, node, signature.parameters, signature.typeParameters);"
    },
    "cast in enterNewScope 2": {
        "file": "src/compiler/checker.ts",
        "text": "return enterNewScope(context as NodeBuilderContext, node, /*expandedParams*/ undefined, typeParameters);"
    },
    "cast in markNodeReuse": {
        "file": "src/compiler/checker.ts",
        "text": "return setTextRange(context as NodeBuilderContext, range, location);"
    },
    "cast in trackExistingEntityName": {
        "file": "src/compiler/checker.ts",
        "text": "return trackExistingEntityName(node, context as NodeBuilderContext);"
    },
    "cast in trackComputedName": {
        "file": "src/compiler/checker.ts",
        "text": "trackComputedName(accessExpression, context.enclosingDeclaration, context as NodeBuilderContext);"
    },
    "cast in getModuleSpecifierOverride": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "cast in canReuseTypeNode": {
        "file": "src/compiler/checker.ts",
        "text": "return canReuseTypeNode(context as NodeBuilderContext, typeNode);"
    },
    "cast in canReuseTypeNodeAnnotation": {
        "file": "src/compiler/checker.ts",
        "text": "const context = syntacticContext as NodeBuilderContext;"
    },
    "createSyntacticTypeNodeBuilder": {
        "file": "src/compiler/expressionToTypeNode.ts",
        "text": "7b27cd2bc803a5b8e97805a5a6f3122bf6463df759e42d66d370cbbda88b1a8a"
    },
    "SyntacticTypeNodeBuilderResolver": {
        "file": "src/compiler/types.ts",
        "text": "/** @internal */\nexport interface SyntacticTypeNodeBuilderResolver {\n    isOptionalParameter(p: ParameterDeclaration): boolean;\n    isUndefinedIdentifierExpression(name: Identifier): boolean;\n    isExpandoFunctionDeclaration(name: FunctionDeclaration | VariableDeclaration): boolean;\n    getAllAccessorDeclarations(declaration: AccessorDeclaration): AllAccessorDeclarations;\n    requiresAddingImplicitUndefined(declaration: ParameterDeclaration | PropertySignature | JSDocParameterTag | JSDocPropertyTag | PropertyDeclaration, symbol: Symbol | undefined, enclosingDeclaration: Node | undefined): boolean;\n    isDefinitelyReferenceToGlobalSymbolObject(node: Node): boolean;\n    isEntityNameVisible(context: SyntacticTypeNodeBuilderContext, entityName: EntityNameOrEntityNameExpression, shouldComputeAliasToMakeVisible?: boolean): SymbolVisibilityResult;\n    serializeExistingTypeNode(context: SyntacticTypeNodeBuilderContext, node: TypeNode, addUndefined?: boolean): TypeNode | undefined;\n    serializeReturnTypeForSignature(context: SyntacticTypeNodeBuilderContext, signatureDeclaration: SignatureDeclaration | JSDocSignature, symbol: Symbol | undefined): TypeNode | undefined;\n    serializeTypeOfExpression(context: SyntacticTypeNodeBuilderContext, expr: Expression): TypeNode;\n    serializeTypeOfDeclaration(context: SyntacticTypeNodeBuilderContext, node: HasInferredType | GetAccessorDeclaration | SetAccessorDeclaration, symbol: Symbol | undefined): TypeNode | undefined;\n    serializeNameOfParameter(context: SyntacticTypeNodeBuilderContext, parameter: ParameterDeclaration): BindingName | string;\n    serializeTypeName(context: SyntacticTypeNodeBuilderContext, node: EntityName, isTypeOf?: boolean, typeArguments?: readonly TypeNode[]): TypeNode | undefined;\n    serializeEntityName(context: SyntacticTypeNodeBuilderContext, node: EntityNameExpression): Expression | undefined;\n    getJsDocPropertyOverride(context: SyntacticTypeNodeBuilderContext, jsDocTypeLiteral: JSDocTypeLiteral, jsDocProperty: JSDocPropertyLikeTag): TypeNode | undefined;\n    enterNewScope(context: SyntacticTypeNodeBuilderContext, node: IntroducesNewScopeNode | ConditionalTypeNode): () => void;\n    markNodeReuse<T extends Node>(context: SyntacticTypeNodeBuilderContext, range: T, location: Node | undefined): T;\n    trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: SyntacticTypeNodeBuilderContext, node: T): { introducesError: boolean; node: T; };\n    trackComputedName(context: SyntacticTypeNodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression): void;\n    evaluateEntityNameExpression(expression: EntityNameExpression): EvaluatorResult;\n    getModuleSpecifierOverride(context: SyntacticTypeNodeBuilderContext, parent: ImportTypeNode, lit: StringLiteral): string | undefined;\n    canReuseTypeNode(context: SyntacticTypeNodeBuilderContext, existing: TypeNode): boolean;\n    canReuseTypeNodeAnnotation(context: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean): boolean;\n    shouldRemoveDeclaration(context: SyntacticTypeNodeBuilderContext, node: DynamicNamedDeclaration): boolean;\n    hasLateBindableName(node: Declaration): node is LateBoundDeclaration | LateBoundBinaryExpressionDeclaration;\n    createRecoveryBoundary(context: SyntacticTypeNodeBuilderContext): {\n        startRecoveryScope(): () => void;\n        finalizeBoundary(): boolean;\n        markError(): void;\n        hadError(): boolean;\n    };\n}"
    },
    "SyntacticNodeBuilder": {
        "file": "src/compiler/types.ts",
        "text": "/** @internal */\nexport interface SyntacticNodeBuilder {\n    serializeTypeOfDeclaration: (node: HasInferredType, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\n    serializeReturnTypeForSignature: (signature: SignatureDeclaration | JSDocSignature, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\n    serializeTypeOfExpression: (expr: Expression | JsxAttributeValue, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean, preserveLiterals?: boolean) => TypeNode;\n    tryReuseExistingTypeNode: (context: SyntacticTypeNodeBuilderContext, existing: TypeNode) => TypeNode | undefined;\n    serializeTypeOfAccessor: (accessor: AccessorDeclaration, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\n}"
    },
    "SyntacticTypeNodeBuilderContext": {
        "file": "src/compiler/types.ts",
        "text": "/** @internal */\nexport interface SyntacticTypeNodeBuilderContext {\n    flags: NodeBuilderFlags;\n    readonly tracker: Required<Pick<SymbolTracker, \"reportInferenceFallback\">>;\n    enclosingFile: SourceFile | undefined;\n    enclosingDeclaration: Node | undefined;\n    approximateLength: number;\n    noInferenceFallback?: boolean | undefined;\n    suppressReportInferenceFallback: boolean;\n}"
    },
    "NodeBuilderContext": {
        "file": "src/compiler/checker.ts",
        "text": "interface NodeBuilderContext extends SyntacticTypeNodeBuilderContext {\n    enclosingDeclaration: Node | undefined;\n    /**\n     * `enclosingFile` is generated from the initial `enclosingDeclaration` and\n     * is used to ensure text ranges for generated nodes are not set based on nodes from outside\n     * the original input's containing file. Checking the `enclosingDeclaration` at the time of\n     * `setTextRange` is not sufficient, as the `enclosingDeclaration` is modified by the node builder\n     * as it decends into some types as a shortcut to making certain scopes visible, and may be modified\n     * into a declaration in a different file from the original input `enclosingDeclaration`!\n     */\n    enclosingFile: SourceFile | undefined;\n    flags: NodeBuilderFlags;\n    internalFlags: InternalNodeBuilderFlags;\n    tracker: SymbolTrackerImpl;\n    /* Maximum depth we're allowed to expand names. */\n    readonly maxExpansionDepth: number;\n    /* Maximum length before we truncate the output. */\n    readonly maxTruncationLength: number;\n\n    // State\n    encounteredError: boolean;\n    reportedDiagnostic: boolean;\n    trackedSymbols: TrackedSymbol[] | undefined;\n    visitedTypes: Set<number> | undefined;\n    symbolDepth: Map<string, number> | undefined;\n    inferTypeParameters: TypeParameter[] | undefined;\n    approximateLength: number;\n    truncating: boolean;\n    mustCreateTypeParameterSymbolList: boolean;\n    typeParameterSymbolList: Set<number> | undefined;\n    mustCreateTypeParametersNamesLookups: boolean;\n    typeParameterNames: Map<TypeId, Identifier> | undefined;\n    typeParameterNamesByText: Set<string> | undefined;\n    typeParameterNamesByTextNextNameCount: Map<string, number> | undefined;\n    usedSymbolNames: Set<string> | undefined;\n    remappedSymbolNames: Map<SymbolId, string> | undefined;\n    remappedSymbolReferences: Map<SymbolId, Symbol> | undefined;\n    enclosingSymbolTypes: Map<SymbolId, Type>;\n    reverseMappedStack: ReverseMappedSymbol[] | undefined;\n    bundled: boolean;\n    mapper: TypeMapper | undefined;\n    /* How many levels of nested names we have expanded so far. */\n    depth: number;\n    suppressReportInferenceFallback: boolean;\n    typeStack: number[];\n\n    // Output\n    out: WriterContextOut;\n}"
    },
    "syntacticBuilderResolver": {
        "file": "src/compiler/checker.ts",
        "text": "const syntacticBuilderResolver: SyntacticTypeNodeBuilderResolver = {\n            evaluateEntityNameExpression,\n            isExpandoFunctionDeclaration,\n            hasLateBindableName,\n            shouldRemoveDeclaration(context: SyntacticTypeNodeBuilderContext, node: DynamicNamedDeclaration) {\n                return !((context as NodeBuilderContext).internalFlags & InternalNodeBuilderFlags.AllowUnresolvedNames && isEntityNameExpression(node.name.expression) && checkComputedPropertyName(node.name).flags & TypeFlags.Any);\n            },\n            createRecoveryBoundary(context) {\n                return createRecoveryBoundary(context as NodeBuilderContext);\n            },\n            isDefinitelyReferenceToGlobalSymbolObject,\n            getAllAccessorDeclarations: getAllAccessorDeclarationsForDeclaration,\n            requiresAddingImplicitUndefined(declaration: ParameterDeclaration | JSDocParameterTag | PropertyDeclaration | PropertySignature | JSDocPropertyTag, symbol: Symbol | undefined, enclosingDeclaration: Node | undefined): boolean {\n                switch (declaration.kind) {\n                    case SyntaxKind.PropertyDeclaration:\n                    case SyntaxKind.PropertySignature:\n                    case SyntaxKind.JSDocPropertyTag:\n                        symbol ??= getSymbolOfDeclaration(declaration);\n                        const type = getTypeOfSymbol(symbol);\n                        return !!(symbol.flags & SymbolFlags.Property && symbol.flags & SymbolFlags.Optional && isOptionalDeclaration(declaration) && (symbol as MappedSymbol).links?.mappedType && containsNonMissingUndefinedType(type));\n                    case SyntaxKind.Parameter:\n                    case SyntaxKind.JSDocParameterTag:\n                        return requiresAddingImplicitUndefined(declaration, enclosingDeclaration);\n                    default:\n                        Debug.assertNever(declaration);\n                }\n            },\n            isOptionalParameter,\n            isUndefinedIdentifierExpression(node: Identifier) {\n                return getSymbolAtLocation(node) === undefinedSymbol;\n            },\n            isEntityNameVisible(context, entityName, shouldComputeAliasToMakeVisible) {\n                return isEntityNameVisible(entityName, context.enclosingDeclaration!, shouldComputeAliasToMakeVisible);\n            },\n            serializeExistingTypeNode(context, typeNode, addUndefined) {\n                return serializeExistingTypeNode(context as NodeBuilderContext, typeNode, !!addUndefined);\n            },\n            serializeReturnTypeForSignature(syntacticContext, signatureDeclaration, symbol) {\n                const context = syntacticContext as NodeBuilderContext;\n                const signature = getSignatureFromDeclaration(signatureDeclaration);\n                symbol ??= getSymbolOfDeclaration(signatureDeclaration);\n                const returnType = context.enclosingSymbolTypes.get(getSymbolId(symbol)) ?? instantiateType(getReturnTypeOfSignature(signature), context.mapper);\n                return serializeInferredReturnTypeForSignature(context, signature, returnType);\n            },\n            serializeTypeOfExpression(syntacticContext, expr) {\n                const context = syntacticContext as NodeBuilderContext;\n                const type = instantiateType(getWidenedType(getRegularTypeOfExpression(expr)), context.mapper);\n                return typeToTypeNodeHelper(type, context);\n            },\n            serializeTypeOfDeclaration(syntacticContext, declaration, symbol) {\n                // Get type of the symbol if this is the valid symbol otherwise get type at location\n                const context = syntacticContext as NodeBuilderContext;\n                symbol ??= getSymbolOfDeclaration(declaration);\n                let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\n                if (type === undefined) {\n                    type = symbol.flags & SymbolFlags.Accessor && declaration.kind === SyntaxKind.SetAccessor ? instantiateType(getWriteTypeOfSymbol(symbol), context.mapper) :\n                        symbol && !(symbol.flags & (SymbolFlags.TypeLiteral | SymbolFlags.Signature))\n                        ? instantiateType(getWidenedLiteralType(getTypeOfSymbol(symbol)), context.mapper)\n                        : errorType;\n                }\n                const addUndefinedForParameter = declaration && (isParameter(declaration) || isJSDocParameterTag(declaration)) && requiresAddingImplicitUndefined(declaration, context.enclosingDeclaration);\n                if (addUndefinedForParameter) {\n                    type = getOptionalType(type);\n                }\n                return serializeInferredTypeForDeclaration(symbol, context, type);\n            },\n            serializeNameOfParameter(context, parameter) {\n                return parameterToParameterDeclarationName(getSymbolOfDeclaration(parameter), parameter, context as NodeBuilderContext);\n            },\n            serializeEntityName(syntacticContext, node) {\n                const context = syntacticContext as NodeBuilderContext;\n                const symbol = getSymbolAtLocation(node, /*ignoreErrors*/ true);\n                if (!symbol) return undefined;\n                if (!isValueSymbolAccessible(symbol, context.enclosingDeclaration)) return undefined;\n                return symbolToExpression(symbol, context, SymbolFlags.Value | SymbolFlags.ExportValue);\n            },\n            serializeTypeName(context, node, isTypeOf, typeArguments) {\n                return serializeTypeName(context as NodeBuilderContext, node, isTypeOf, typeArguments);\n            },\n            getJsDocPropertyOverride(syntacticContext, jsDocTypeLiteral, jsDocProperty) {\n                const context = syntacticContext as NodeBuilderContext;\n                const name = isIdentifier(jsDocProperty.name) ? jsDocProperty.name : jsDocProperty.name.right;\n                const typeViaParent = getTypeOfPropertyOfType(getTypeFromTypeNode(context, jsDocTypeLiteral), name.escapedText);\n                const overrideTypeNode = typeViaParent && jsDocProperty.typeExpression && getTypeFromTypeNode(context, jsDocProperty.typeExpression.type) !== typeViaParent ? typeToTypeNodeHelper(typeViaParent, context) : undefined;\n                return overrideTypeNode;\n            },\n            enterNewScope(context, node) {\n                if (isFunctionLike(node) || isJSDocSignature(node)) {\n                    const signature = getSignatureFromDeclaration(node);\n                    return enterNewScope(context as NodeBuilderContext, node, signature.parameters, signature.typeParameters);\n                }\n                else {\n                    const typeParameters = isConditionalTypeNode(node) ? getInferTypeParameters(node) :\n                        [getDeclaredTypeOfTypeParameter(getSymbolOfDeclaration(node.typeParameter))];\n                    return enterNewScope(context as NodeBuilderContext, node, /*expandedParams*/ undefined, typeParameters);\n                }\n            },\n            markNodeReuse<T extends Node>(context: SyntacticTypeNodeBuilderContext, range: T, location: Node | undefined) {\n                return setTextRange(context as NodeBuilderContext, range, location);\n            },\n            trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: SyntacticTypeNodeBuilderContext, node: T) {\n                return trackExistingEntityName(node, context as NodeBuilderContext);\n            },\n            trackComputedName(context: SyntacticTypeNodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression) {\n                trackComputedName(accessExpression, context.enclosingDeclaration, context as NodeBuilderContext);\n            },\n            getModuleSpecifierOverride(syntacticContext, parent, lit) {\n                const context = syntacticContext as NodeBuilderContext;\n                if (context.bundled || context.enclosingFile !== getSourceFileOfNode(lit)) {\n                    let name = lit.text;\n                    const originalName = name;\n                    const nodeSymbol = getNodeLinks(parent).resolvedSymbol;\n                    const meaning = parent.isTypeOf ? SymbolFlags.Value : SymbolFlags.Type;\n                    const parentSymbol = nodeSymbol\n                        && isSymbolAccessible(nodeSymbol, context.enclosingDeclaration, meaning, /*shouldComputeAliasesToMakeVisible*/ false).accessibility === SymbolAccessibility.Accessible\n                        && lookupSymbolChain(nodeSymbol, context, meaning, /*yieldModuleSymbol*/ true)[0];\n                    if (parentSymbol && isExternalModuleSymbol(parentSymbol)) {\n                        name = getSpecifierForModuleSymbol(parentSymbol, context);\n                    }\n                    else {\n                        const targetFile = getExternalModuleFileFromDeclaration(parent);\n                        if (targetFile) {\n                            name = getSpecifierForModuleSymbol(targetFile.symbol, context);\n                        }\n                    }\n                    if (name.includes(\"/node_modules/\")) {\n                        context.encounteredError = true;\n                        if (context.tracker.reportLikelyUnsafeImportRequiredError) {\n                            context.tracker.reportLikelyUnsafeImportRequiredError(name, nodeSymbol ? unescapeLeadingUnderscores(nodeSymbol.escapedName) : undefined);\n                        }\n                    }\n                    if (name !== originalName) {\n                        return name;\n                    }\n                }\n            },\n            canReuseTypeNode(context, typeNode) {\n                return canReuseTypeNode(context as NodeBuilderContext, typeNode);\n            },\n            canReuseTypeNodeAnnotation(syntacticContext: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean) {\n                const context = syntacticContext as NodeBuilderContext;\n                if (context.enclosingDeclaration === undefined) return false;\n\n                symbol ??= getSymbolOfDeclaration(node);\n                let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\n                if (type === undefined) {\n                    if (symbol.flags & SymbolFlags.Accessor) {\n                        type = node.kind === SyntaxKind.SetAccessor ? getWriteTypeOfSymbol(symbol) : getTypeOfAccessors(symbol);\n                    }\n                    else if (isValueSignatureDeclaration(node)) {\n                        type = getReturnTypeOfSignature(getSignatureFromDeclaration(node));\n                    }\n                    else {\n                        type = getTypeOfSymbol(symbol);\n                    }\n                }\n                let annotationType = getTypeFromTypeNodeWithoutContext(existing);\n                if (isErrorType(annotationType)) {\n                    // allow \"reusing\" type nodes that resolve to error types\n                    // those can't truly be reused but it prevents cascading errors in isolatedDeclarations\n                    // for source with errors there is no guarantee to emit correct code anyway\n                    return true;\n                }\n                if (requiresAddingUndefined && annotationType) {\n                    annotationType = addOptionality(annotationType, !isParameter(node));\n                }\n                return !!annotationType && typeNodeIsEquivalentToType(node, type, annotationType) && existingTypeNodeIsNotReferenceOrIsReferenceWithCompatibleTypeArgumentCount(existing, type);\n            },\n        };"
    },
    "createNodeBuilder return": {
        "file": "src/compiler/checker.ts",
        "text": "return {\n            syntacticBuilderResolver,\n            typeToTypeNode: (type: Type, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker, maximumLength?: number, verbosityLevel?: number, out?: WriterContextOut) => withContext(enclosingDeclaration, flags, internalFlags, tracker, maximumLength, verbosityLevel, context => typeToTypeNodeHelper(type, context), out),\n            typePredicateToTypePredicateNode: (typePredicate: TypePredicate, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => typePredicateToTypePredicateNodeHelper(typePredicate, context)),\n            serializeTypeForDeclaration: (declaration: HasInferredType, symbol: Symbol, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => syntacticNodeBuilder.serializeTypeOfDeclaration(declaration, symbol, context)),\n            serializeReturnTypeForSignature: (signature: SignatureDeclaration, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => syntacticNodeBuilder.serializeReturnTypeForSignature(signature, getSymbolOfDeclaration(signature), context)),\n            serializeTypeForExpression: (expr: Expression, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => syntacticNodeBuilder.serializeTypeOfExpression(expr, context)),\n            indexInfoToIndexSignatureDeclaration: (indexInfo: IndexInfo, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => indexInfoToIndexSignatureDeclarationHelper(indexInfo, context, /*typeNode*/ undefined)),\n            signatureToSignatureDeclaration: (signature: Signature, kind: SignatureDeclaration[\"kind\"], enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker, maximumLength?: number, verbosityLevel?: number, out?: WriterContextOut) => withContext(enclosingDeclaration, flags, internalFlags, tracker, maximumLength, verbosityLevel, context => signatureToSignatureDeclarationHelper(signature, kind, context), out),\n            symbolToEntityName: (symbol: Symbol, meaning: SymbolFlags, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToName(symbol, context, meaning, /*expectsIdentifier*/ false)),\n            symbolToExpression: (symbol: Symbol, meaning: SymbolFlags, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToExpression(symbol, context, meaning)),\n            symbolToTypeParameterDeclarations: (symbol: Symbol, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => typeParametersToTypeParameterDeclarations(symbol, context)),\n            symbolToParameterDeclaration: (symbol: Symbol, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToParameterDeclaration(symbol, context)),\n            typeParameterToDeclaration: (parameter: TypeParameter, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker, maximumLength?: number, verbosityLevel?: number, out?: WriterContextOut) => withContext(enclosingDeclaration, flags, internalFlags, tracker, maximumLength, verbosityLevel, context => typeParameterToDeclaration(parameter, context), out),\n            symbolTableToDeclarationStatements: (symbolTable: SymbolTable, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolTableToDeclarationStatements(symbolTable, context)),\n            symbolToNode: (symbol: Symbol, meaning: SymbolFlags, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToNode(symbol, context, meaning)),\n            symbolToDeclarations,\n        };"
    },
    "nodeBuilder": {
        "file": "src/compiler/checker.ts",
        "text": "var nodeBuilder = createNodeBuilder();"
    },
    "syntacticNodeBuilder": {
        "file": "src/compiler/checker.ts",
        "text": "var syntacticNodeBuilder = createSyntacticTypeNodeBuilder(compilerOptions, nodeBuilder.syntacticBuilderResolver);"
    },
    "builder references": {
        "file": "src/compiler/checker.ts",
        "text": [
            "const typeNode = syntacticNodeBuilder.tryReuseExistingTypeNode(context, existing);",
            "return !canPossiblyExpandType(type, context) && typeNode && getTypeFromTypeNode(context, typeNode) === type && syntacticNodeBuilder.tryReuseExistingTypeNode(context, typeNode)\n                || typeToTypeNodeHelper(type, context);",
            "result = syntacticNodeBuilder.serializeTypeOfAccessor(decl, symbol, context);",
            "result = syntacticNodeBuilder.serializeTypeOfDeclaration(decl, symbol, context);",
            "returnTypeNode = syntacticNodeBuilder.serializeReturnTypeForSignature(signature.declaration, declarationSymbol, context);",
            "const clone = syntacticNodeBuilder.tryReuseExistingTypeNode(context, typeNode);",
            "const typeNode = jsdocAliasDecl && jsdocAliasDecl.typeExpression\n                        && isJSDocTypeExpression(jsdocAliasDecl.typeExpression)\n                        && syntacticNodeBuilder.tryReuseExistingTypeNode(context, jsdocAliasDecl.typeExpression.type)\n                    || typeToTypeNodeHelper(aliasType, context);",
            "return cleanup(factory.createExpressionWithTypeArguments(\n                        expr,\n                        map(e.typeArguments, a =>\n                            syntacticNodeBuilder.tryReuseExistingTypeNode(context, a)\n                            || typeToTypeNodeHelper(getTypeFromTypeNode(context, a), context)),\n                    ));"
        ]
    }
};

function drift(pin, file) {
    throw new Error(`tracker generic context: ${pin} text drift in ${file}`);
}
function already(file) {
    throw new Error(`tracker generic context: already adapted in ${file}`);
}
function checkEndings(text, file) {
    if (/\r(?!\n)/.test(text) || (text.includes('\r\n') && /(?<!\r)\n/.test(text))) {
        throw new Error(`tracker generic context: mixed or bare CR line endings in ${file}`);
    }
}
function collect(root, match, descend = () => true) {
    const result = [];
    function visit(node) {
        if (match(node)) result.push(node);
        if (descend(node)) ts.forEachChild(node, visit);
    }
    visit(root);
    return result;
}
function parent(node, match) {
    while (node && !match(node)) node = node.parent;
    return node;
}
function one(nodes, pin, file) {
    if (nodes.length !== 1) drift(pin, file);
    return nodes[0];
}
function named(nodes, predicate, name, pin, file) {
    return one(nodes.filter(node => predicate(node) && node.name?.text === name), pin, file);
}
const normalize = text => text.replace(/\r\n/g, '\n');
const pinText = node => {
    const source = node.getSourceFile();
    return normalize(source.text.slice(node.getStart(source, true), node.end));
};
const digest = text => createHash('sha256').update(text).digest('hex');

function parse(file, text) {
    const source = file.endsWith('.json') ? ts.parseJsonText(file, text) :
        ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if (source.parseDiagnostics.length) throw new Error(`tracker generic context: ${file} does not parse`);
    return source;
}

// Answers TypeScript's config parser and resolver through `read`, which takes a path within the tree
// and gives its text, or undefined for a file that isn't there.
function treeHost(read) {
    const relative = name => path.posix.relative(virtualRoot, name);
    return {
        useCaseSensitiveFileNames: true,
        readDirectory: () => [],
        fileExists: name => read(relative(name)) !== undefined,
        readFile: name => read(relative(name)),
    };
}

// The compiler's options as tsc computes them, with every config it extends applied.
function compilerOptions(host) {
    const name = virtualRoot + compilerConfig;
    const refuse = diagnostic => {
        const reason = ts.flattenDiagnosticMessageText(diagnostic.messageText, ' ');
        throw new Error(`tracker generic context: ${compilerConfig} can't be read: ${reason}`);
    };
    const config = ts.parseConfigFileTextToJson(name, host.readFile(name));
    if (config.error) refuse(config.error);
    const parsed = ts.parseJsonConfigFileContent(config.config, host, path.posix.dirname(name), undefined, name);
    // 18003 is "no inputs were found", which a host that lists no directory always earns.
    const error = parsed.errors.find(diagnostic => diagnostic.code !== 18003);
    if (error) refuse(error);
    return parsed.options;
}

// Returns the barrel's one star export of the creator's module, after checking the binding path.
function checkBinding(inputs, source) {
    const namespaces = parse(barrel, inputs[barrel]);
    const imports = source.statements.filter(ts.isImportDeclaration);
    const callerModules = source.statements.filter(node =>
        ts.isImportDeclaration(node) || ts.isImportEqualsDeclaration(node) || ts.isExportDeclaration(node));
    const routes = [[checker, callerModules], [barrel, namespaces.statements]];
    const relative = (specifier, file) => {
        if (!/^\.{1,2}\//.test(specifier)) {
            throw new Error(`tracker generic context: non-relative specifier on the binding path in ${file}`);
        }
    };
    for (const [file, statements] of routes) {
        for (const node of statements) {
            if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier) {
                relative(node.moduleSpecifier.text, file);
            }
            if (ts.isImportEqualsDeclaration(node) && ts.isExternalModuleReference(node.moduleReference)) {
                relative(node.moduleReference.expression?.text ?? '', file);
            }
        }
    }
    checkImportBlock(source, imports);
    const host = treeHost(file => inputs[file]);
    const options = compilerOptions(host);
    for (const [specifier, from, to] of [[barrelSpecifier, checker, barrel], [creatorSpecifier, barrel, expression]]) {
        const found = ts.resolveModuleName(specifier, virtualRoot + from, options, host).resolvedModule;
        if (found?.resolvedFileName !== virtualRoot + to) {
            throw new Error(`tracker generic context: ${specifier} from ${from} no longer resolves to ${to}`);
        }
    }
    const stars = namespaces.statements.filter(node => ts.isExportDeclaration(node) && !node.exportClause &&
        !node.isTypeOnly && node.moduleSpecifier.text === creatorSpecifier);
    if (stars.length !== 1) {
        throw new Error(`tracker generic context: ${barrel} needs exactly one export * from "${creatorSpecifier}"`);
    }
    return stars[0];
}
function checkImportBlock(source, imports) {
    if (source.statements.some(ts.isImportEqualsDeclaration)) {
        throw new Error(`tracker generic context: ${checker} text drift`);
    }
    const importText = imports.length && normalize(source.text.slice(imports[0].getStart(source, true), imports.at(-1).end));
    if (!importText || digest(importText) !== importPin) {
        throw new Error(`tracker generic context: ${checker} text drift`);
    }
}

function checkReceivers(source, bindings) {
    const names = new Set(bindings.map(binding => binding.name.text));
    const exempt = new Set(bindings.map(binding => binding.name));
    const uses = collect(source, node => ts.isIdentifier(node) && names.has(node.text));
    const statements = new Map();
    const refusal = name => {
        throw new Error(`tracker generic context: ${name} used other than as a property receiver in ${checker}`);
    };
    for (const use of uses) {
        if (exempt.has(use)) continue;
        const access = use.parent;
        if (!ts.isPropertyAccessExpression(access) || access.expression !== use ||
            access.questionDotToken || !ts.isIdentifier(access.name)) refusal(use.text);
        const statement = parent(use, ts.isStatement);
        if (!statements.has(statement)) statements.set(statement, use.text);
    }
    const [template] = collect(source, node => ts.isTemplateExpression(node) &&
        statements.has(parent(node, ts.isStatement)));
    if (template) refusal(statements.get(parent(template, ts.isStatement)));
}

function outside(name, source, node) {
    const position = node && source.getLineAndCharacterOfPosition(node.getStart(source));
    const site = position ? `:${position.line + 1}:${position.character + 1}` : '';
    throw new Error(`tracker generic context: ${name} occurs outside its pinned sites in ${checker}${site}`);
}

function checkOccurrences(located) {
    const { sources, typeChecker, nodeBuilderOwner, nodeBuilder, call, checkerTokens } = located;
    const source = sources[checker];
    const imports = source.statements.filter(ts.isImportDeclaration);
    const imported = name => imports.flatMap(statement => {
        const bindings = statement.importClause?.namedBindings;
        return bindings && ts.isNamedImports(bindings) ?
            bindings.elements.filter(specifier => specifier.name.text === name && !specifier.propertyName)
                .map(specifier => specifier.name) : [];
    });
    const fixedSites = {
        [creatorName]: [...imported(creatorName), call.initializer?.expression],
        createNodeBuilder: [nodeBuilderOwner.name, nodeBuilder.initializer?.expression],
        createTypeChecker: [typeChecker.name],
    };
    for (const [name, rule] of Object.entries(checkerNames)) {
        if (rule.occurrences === undefined) continue;
        const uses = checkerTokens.filter(node => ts.isIdentifier(node) && node.text === name);
        const sites = fixedSites[name];
        const stray = sites && uses.find(node => !sites.includes(node));
        if (stray || uses.length !== rule.occurrences) {
            outside(name, source, stray ?? uses[rule.occurrences]);
        }
    }
}

function checkTypeDeclarations(located) {
    const { sources, pins, checkerTokens } = located;
    const source = sources[checker];
    for (const [name, rule] of Object.entries(checkerNames)) {
        if (!rule.declaration) continue;
        const declarations = checkerTokens.filter(node => ts.isIdentifier(node) &&
            node.text === name && node.parent.name === node && typeDeclarationKinds.has(node.parent.kind));
        const pinned = rule.declaration === 'interface' ? pins[name].name :
            rule.declaration === 'import' ? declarations.find(node => ts.isImportSpecifier(node.parent) &&
                !node.parent.propertyName && node.parent.isTypeOnly &&
                node.parent.parent.parent.parent.parent === source) : undefined;
        const stray = declarations.find(node => node !== pinned);
        if (stray || (!pinned && rule.declaration !== 'absent')) outside(name, source, stray);
    }
}

function checkLiterals(located) {
    const source = located.sources[checker];
    const literal = located.checkerTokens.find(node => !ts.isIdentifier(node));
    if (literal) outside(literal.text, source, literal);
}

function locate(inputs) {
    assert.equal(ts.version, '6.0.3');
    for (const file of files) checkEndings(inputs[file], file);
    const sources = Object.fromEntries(files.map(file =>
        [file, parse(file, inputs[file])]));
    const s = sources[checker];
    const declaration = (file, predicate, name) =>
        named(sources[file].statements, predicate, name, name, file);
    const creator = declaration(expression, ts.isFunctionDeclaration, creatorName);
    const resolver = declaration(types, ts.isInterfaceDeclaration, resolverName);
    const builder = declaration(types, ts.isInterfaceDeclaration, builderName);
    for (const node of [creator, resolver, builder]) {
        if (node.typeParameters?.some(parameter => parameter.getText() === constraint.slice(1, -1))) {
            already(node.getSourceFile().fileName);
        }
    }
    const typeChecker = named(s.statements, ts.isFunctionDeclaration, 'createTypeChecker', 'nodeBuilder', checker);
    if (!typeChecker.body) drift('nodeBuilder', checker);
    const nodeBuilderOwner = named(typeChecker.body.statements, ts.isFunctionDeclaration,
        'createNodeBuilder', 'syntacticBuilderResolver', checker);
    if (!nodeBuilderOwner.body) drift('syntacticBuilderResolver', checker);
    function variable(owner, name) {
        const declarations = owner.body.statements.filter(ts.isVariableStatement)
            .flatMap(statement => [...statement.declarationList.declarations]);
        return named(declarations, ts.isVariableDeclaration, name, name, checker);
    }
    const resolverObject = variable(nodeBuilderOwner, 'syntacticBuilderResolver');
    if (resolverObject.type?.getText() === resolverName + contextArgument) already(checker);
    const nodeBuilder = variable(typeChecker, 'nodeBuilder');
    const call = variable(typeChecker, 'syntacticNodeBuilder');
    const returned = one(nodeBuilderOwner.body.statements.filter(ts.isReturnStatement),
        'createNodeBuilder return', checker);
    const pins = {
        'expressionToTypeNode import': one(
            sources[expression].statements.filter(ts.isImportDeclaration),
            'expressionToTypeNode import', expression),
        [creatorName]: creator,
        [resolverName]: resolver,
        [builderName]: builder,
        [contextName]: declaration(types, ts.isInterfaceDeclaration, contextName),
        NodeBuilderContext: declaration(checker, ts.isInterfaceDeclaration, 'NodeBuilderContext'),
        syntacticBuilderResolver: resolverObject.parent.parent,
        'createNodeBuilder return': returned,
        nodeBuilder: nodeBuilder.parent.parent,
        syntacticNodeBuilder: call.parent.parent,
    };
    const initializer = resolverObject.initializer;
    if (!initializer || !ts.isObjectLiteralExpression(initializer)) drift('syntacticBuilderResolver', checker);
    const casts = new Map();
    for (const method of initializer.properties.filter(ts.isMethodDeclaration)) {
        const assertions = collect(method, node => ts.isAsExpression(node) &&
            node.type.getText() === 'NodeBuilderContext');
        assertions.forEach((node, index) => {
            const key = 'cast in ' + method.name.getText() + (index ? ' ' + (index + 1) : '');
            if (casts.has(key)) drift(key, checker);
            casts.set(key, node);
            pins[key] = parent(node, ts.isStatement);
        });
    }
    const checkerTokens = collect(s, node => (ts.isIdentifier(node) || ts.isStringLiteral(node) ||
        ts.isNoSubstitutionTemplateLiteral(node)) &&
        Object.hasOwn(checkerNames, node.text));
    const references = checkerTokens.filter(node =>
        ['syntacticBuilderResolver', 'syntacticNodeBuilder'].includes(node.text))
        .map(node => parent(node, ts.isStatement))
        .filter(node => node && ![pins.syntacticBuilderResolver, returned, pins.syntacticNodeBuilder].includes(node));
    pins['builder references'] = [...new Set(references)].sort((a, b) => a.getStart() - b.getStart());
    return { sources, pins, casts, creator, resolver, builder, resolverObject, call, nodeBuilder,
        typeChecker, nodeBuilderOwner, checkerTokens };
}

function editsFor(located) {
    const { creator, resolver, builder, casts, resolverObject, call } = located;
    const edits = Object.fromEntries(files.map(file => [file, []]));
    function put(node, start, end, replacement) {
        const source = node.getSourceFile();
        assert(!/[\r\n]/.test(source.text.slice(start, end)));
        assert(!/[\r\n]/.test(replacement));
        edits[source.fileName].push({start, end, replacement});
    }
    const replace = (node, text) => put(node, node.getStart(), node.end, text);
    const append = (node, text) => put(node, node.end, node.end, text);
    for (const node of [creator, resolver, builder]) append(node.name, constraint);
    for (const [scope, type] of [[creator, 'C'], [resolver, 'C'], [builder, 'C'], [resolverObject, 'NodeBuilderContext']]) {
        for (const parameter of collect(scope, node => ts.isParameter(node) && node.type?.getText() === contextName)) {
            replace(parameter.type, type);
        }
    }
    replace(creator.parameters[1].type, resolverName + '<C>');
    replace(creator.type, builderName + '<C>');
    replace(resolverObject.type, resolverName + contextArgument);
    append(call.initializer.expression, contextArgument);
    for (const [key, cast] of casts) {
        if (ts.isParenthesizedExpression(cast.parent) && ts.isPropertyAccessExpression(cast.parent.parent)) {
            assert(ts.isIdentifier(cast.expression));
            replace(cast.parent, cast.expression.getText());
        } else {
            put(cast, cast.expression.end, cast.end, '');
        }
    }
    return edits;
}

function editedTypeNames(sources, edits) {
    const names = new Set();
    for (const file of files) {
        const source = sources[file];
        const declarations = collect(source, node =>
            ts.isInterfaceDeclaration(node) || ts.isTypeAliasDeclaration(node) ||
            ts.isClassDeclaration(node) || ts.isEnumDeclaration(node));
        for (const declaration of declarations) {
            if (declaration.name && edits[file].some(({start, end}) =>
                declaration.getStart(source) <= start && end <= declaration.end)) {
                names.add(declaration.name.text);
            }
        }
    }
    return names;
}

function pinnedSpans(located, creatorStar) {
    const spans = Object.fromEntries([...files, barrel].map(file => [file, []]));
    const pinNode = node => {
        const source = node.getSourceFile();
        spans[source.fileName].push({start: node.getStart(source, true), end: node.end});
    };
    for (const node of [...Object.values(located.pins).flat(), creatorStar]) pinNode(node);
    const source = located.sources[checker];
    const imports = source.statements.filter(ts.isImportDeclaration);
    if (imports.length) {
        spans[checker].push({start: imports[0].getStart(source, true), end: imports.at(-1).end});
    }
    return spans;
}

function isQuotedModuleName(node) {
    if (!ts.isStringLiteral(node)) return false;
    const specifier = node.parent;
    if (ts.isImportSpecifier(specifier) || ts.isExportSpecifier(specifier)) {
        return specifier.propertyName === node || specifier.name === node;
    }
    return ts.isNamespaceExport(specifier) && specifier.name === node;
}

function checkEditedTypeUses(inputs, sources, names, pins, edits) {
    for (const [file, text] of Object.entries(inputs)) {
        if (!file.startsWith('src/') || !isSourceFile(file)) continue;
        // Escapes in identifiers and literals can hide the matching spelling.
        if (!text.includes('\\') && ![...names].some(name => text.includes(name))) continue;
        const source = sources[file] ?? ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true,
            ts.getScriptKindFromFileName(file));
        const spans = [...(pins[file] ?? []), ...(edits[file] ?? [])];
        const occurrences = collect(source, node =>
            (ts.isIdentifier(node) || isQuotedModuleName(node)) && names.has(node.text));
        for (const occurrence of occurrences) {
            const start = occurrence.getStart(source);
            if (spans.some(span => span.start <= start && occurrence.end <= span.end)) continue;
            const {line, character} = source.getLineAndCharacterOfPosition(start);
            throw new Error(`tracker generic context: ${occurrence.text} at ${file}:${line + 1}:${character + 1} is outside every pinned or edited span`);
        }
    }
}

function plan(inputs) {
    const located = locate(inputs);
    const { pins } = located;
    checkTypeDeclarations(located);
    const creatorStar = checkBinding(inputs, located.sources[checker]);
    if (digest(pinText(pins['expressionToTypeNode import'])) !== expressionImportPin) {
        drift('expressionToTypeNode import', expression);
    }
    checkReceivers(located.sources[checker], [located.nodeBuilder, located.call]);
    // Check cast statements before their containing resolver declaration.
    for (const [key, expected] of Object.entries(wholePins)) {
        const node = pins[key];
        const actual = Array.isArray(node) ? node.map(pinText) :
            node && pinText(node);
        const matches = key === creatorName ? actual && digest(actual) === expected.text :
            JSON.stringify(actual) === JSON.stringify(expected.text);
        if (!matches) drift(key, expected.file);
    }
    checkLiterals(located);
    checkOccurrences(located);
    const edits = editsFor(located);
    // The creator's name too, so no other module can hand the barrel a second thing by that name.
    const names = new Set([...editedTypeNames(located.sources, edits), creatorName]);
    checkEditedTypeUses(inputs, located.sources, names, pinnedSpans(located, creatorStar), edits);
    return applyEdits(inputs, edits);
}

function applyEdits(inputs, edits) {
    return Object.fromEntries(files.map(file => {
        let last = 0;
        let output = '';
        for (const {start, end, replacement} of edits[file].sort((a, b) => a.start - b.start)) {
            assert(start >= last);
            output += inputs[file].slice(last, start) + replacement;
            last = end;
        }
        return [file, output + inputs[file].slice(last)];
    }));
}

function sourceFiles(tree) {
    tree = path.resolve(tree);
    const found = [];
    function refuse(file) {
        throw new Error(`tracker generic context: ${file} is not a regular file or a directory`);
    }
    if (!fs.lstatSync(tree).isDirectory()) refuse(tree);
    if (!fs.lstatSync(path.join(tree, 'src')).isDirectory()) refuse('src');

    function visit(directory) {
        for (const entry of fs.readdirSync(path.join(tree, directory), {withFileTypes: true})) {
            const file = path.posix.join(directory, entry.name);
            if (entry.isDirectory()) visit(file);
            else if (!entry.isFile()) refuse(file);
            else if (isSourceFile(file)) found.push(file);
        }
    }
    visit('src');
    return found.sort();
}

// The compiler's config and every file TypeScript reads to apply what it extends.
function configFiles(tree) {
    const found = new Set();
    const host = treeHost(file => {
        const name = path.join(tree, file);
        // Nothing outside the tree is read, so a config found only there is one that can't be read.
        if (file.startsWith('../') || !fs.statSync(name, {throwIfNoEntry: false})?.isFile()) return undefined;
        found.add(file);
        return fs.readFileSync(name, 'utf8');
    });
    const name = virtualRoot + compilerConfig;
    const text = host.readFile(name);
    // The planner refuses a config that doesn't parse. Here it's only read for what it names.
    if (text !== undefined) {
        const config = ts.parseConfigFileTextToJson(name, text).config;
        ts.parseJsonConfigFileContent(config, host, path.posix.dirname(name), undefined, name);
    }
    return [...found];
}

function adapt(tree) {
    const scanned = sourceFiles(tree);
    const locations = [...new Set([...inputFiles, ...configFiles(tree), ...scanned])]
        .map(file => [file, path.join(tree, file)]);
    const inputs = Object.fromEntries(locations.map(([file, name]) => [file, fs.readFileSync(name, 'utf8')]));
    const outputs = plan(inputs);
    for (const [file, name] of locations) {
        assert.equal(fs.readFileSync(name, 'utf8'), inputs[file], `${file}: changed during planning`);
    }
    for (const [file, name] of locations) {
        if (Object.hasOwn(outputs, file) && outputs[file] !== inputs[file]) fs.writeFileSync(name, outputs[file]);
    }
    return {files: files.filter(file => inputs[file] !== outputs[file]).length};
}

module.exports = { adapt, plan, files, inputFiles, locate, editsFor, editedTypeNames };
if (require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
