'use strict';

const assert = require('node:assert/strict');
const { execFile, execFileSync } = require('node:child_process');
const { promisify } = require('node:util');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { adapt, plan, files, inputFiles, locate, editsFor, editedTypeNames } = require('./adapt.cjs');

const ref = 'refs/stage3/99-seats-51804mx-tracker-generic-context';
const [checker, expression, types] = files;
// Independent fixture from the measured round 05 diff. Hunk bodies retain CRLF.
const hunks = {
    "src/compiler/checker.ts": [
        "     var checkBinaryExpression = createCheckBinaryExpression();\r\n     var emitResolver = createResolver();\r\n     var nodeBuilder = createNodeBuilder();\r\n-    var syntacticNodeBuilder = createSyntacticTypeNodeBuilder(compilerOptions, nodeBuilder.syntacticBuilderResolver);\r\n+    var syntacticNodeBuilder = createSyntacticTypeNodeBuilder<NodeBuilderContext>(compilerOptions, nodeBuilder.syntacticBuilderResolver);\r\n     var evaluate = createEvaluator({\r\n         evaluateElementAccessExpression,\r\n         evaluateEntityNameExpression,\r\n",
        "         return getTypeFromTypeNode(node);\r\n     }\r\n     function createNodeBuilder() {\r\n-        const syntacticBuilderResolver: SyntacticTypeNodeBuilderResolver = {\r\n+        const syntacticBuilderResolver: SyntacticTypeNodeBuilderResolver<NodeBuilderContext> = {\r\n             evaluateEntityNameExpression,\r\n             isExpandoFunctionDeclaration,\r\n             hasLateBindableName,\r\n-            shouldRemoveDeclaration(context: SyntacticTypeNodeBuilderContext, node: DynamicNamedDeclaration) {\r\n-                return !((context as NodeBuilderContext).internalFlags & InternalNodeBuilderFlags.AllowUnresolvedNames && isEntityNameExpression(node.name.expression) && checkComputedPropertyName(node.name).flags & TypeFlags.Any);\r\n+            shouldRemoveDeclaration(context: NodeBuilderContext, node: DynamicNamedDeclaration) {\r\n+                return !(context.internalFlags & InternalNodeBuilderFlags.AllowUnresolvedNames && isEntityNameExpression(node.name.expression) && checkComputedPropertyName(node.name).flags & TypeFlags.Any);\r\n             },\r\n             createRecoveryBoundary(context) {\r\n-                return createRecoveryBoundary(context as NodeBuilderContext);\r\n+                return createRecoveryBoundary(context);\r\n             },\r\n             isDefinitelyReferenceToGlobalSymbolObject,\r\n             getAllAccessorDeclarations: getAllAccessorDeclarationsForDeclaration,\r\n",
        "                 return isEntityNameVisible(entityName, context.enclosingDeclaration!, shouldComputeAliasToMakeVisible);\r\n             },\r\n             serializeExistingTypeNode(context, typeNode, addUndefined) {\r\n-                return serializeExistingTypeNode(context as NodeBuilderContext, typeNode, !!addUndefined);\r\n+                return serializeExistingTypeNode(context, typeNode, !!addUndefined);\r\n             },\r\n             serializeReturnTypeForSignature(syntacticContext, signatureDeclaration, symbol) {\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+                const context = syntacticContext;\r\n                 const signature = getSignatureFromDeclaration(signatureDeclaration);\r\n                 symbol ??= getSymbolOfDeclaration(signatureDeclaration);\r\n                 const returnType = context.enclosingSymbolTypes.get(getSymbolId(symbol)) ?? instantiateType(getReturnTypeOfSignature(signature), context.mapper);\r\n                 return serializeInferredReturnTypeForSignature(context, signature, returnType);\r\n             },\r\n             serializeTypeOfExpression(syntacticContext, expr) {\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+                const context = syntacticContext;\r\n                 const type = instantiateType(getWidenedType(getRegularTypeOfExpression(expr)), context.mapper);\r\n                 return typeToTypeNodeHelper(type, context);\r\n             },\r\n             serializeTypeOfDeclaration(syntacticContext, declaration, symbol) {\r\n                 // Get type of the symbol if this is the valid symbol otherwise get type at location\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+                const context = syntacticContext;\r\n                 symbol ??= getSymbolOfDeclaration(declaration);\r\n                 let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\r\n                 if (type === undefined) {\r\n",
        "                 return serializeInferredTypeForDeclaration(symbol, context, type);\r\n             },\r\n             serializeNameOfParameter(context, parameter) {\r\n-                return parameterToParameterDeclarationName(getSymbolOfDeclaration(parameter), parameter, context as NodeBuilderContext);\r\n+                return parameterToParameterDeclarationName(getSymbolOfDeclaration(parameter), parameter, context);\r\n             },\r\n             serializeEntityName(syntacticContext, node) {\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+                const context = syntacticContext;\r\n                 const symbol = getSymbolAtLocation(node, /*ignoreErrors*/ true);\r\n                 if (!symbol) return undefined;\r\n                 if (!isValueSymbolAccessible(symbol, context.enclosingDeclaration)) return undefined;\r\n                 return symbolToExpression(symbol, context, SymbolFlags.Value | SymbolFlags.ExportValue);\r\n             },\r\n             serializeTypeName(context, node, isTypeOf, typeArguments) {\r\n-                return serializeTypeName(context as NodeBuilderContext, node, isTypeOf, typeArguments);\r\n+                return serializeTypeName(context, node, isTypeOf, typeArguments);\r\n             },\r\n             getJsDocPropertyOverride(syntacticContext, jsDocTypeLiteral, jsDocProperty) {\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+                const context = syntacticContext;\r\n                 const name = isIdentifier(jsDocProperty.name) ? jsDocProperty.name : jsDocProperty.name.right;\r\n                 const typeViaParent = getTypeOfPropertyOfType(getTypeFromTypeNode(context, jsDocTypeLiteral), name.escapedText);\r\n                 const overrideTypeNode = typeViaParent && jsDocProperty.typeExpression && getTypeFromTypeNode(context, jsDocProperty.typeExpression.type) !== typeViaParent ? typeToTypeNodeHelper(typeViaParent, context) : undefined;\r\n",
        "             enterNewScope(context, node) {\r\n                 if (isFunctionLike(node) || isJSDocSignature(node)) {\r\n                     const signature = getSignatureFromDeclaration(node);\r\n-                    return enterNewScope(context as NodeBuilderContext, node, signature.parameters, signature.typeParameters);\r\n+                    return enterNewScope(context, node, signature.parameters, signature.typeParameters);\r\n                 }\r\n                 else {\r\n                     const typeParameters = isConditionalTypeNode(node) ? getInferTypeParameters(node) :\r\n                         [getDeclaredTypeOfTypeParameter(getSymbolOfDeclaration(node.typeParameter))];\r\n-                    return enterNewScope(context as NodeBuilderContext, node, /*expandedParams*/ undefined, typeParameters);\r\n+                    return enterNewScope(context, node, /*expandedParams*/ undefined, typeParameters);\r\n                 }\r\n             },\r\n-            markNodeReuse<T extends Node>(context: SyntacticTypeNodeBuilderContext, range: T, location: Node | undefined) {\r\n-                return setTextRange(context as NodeBuilderContext, range, location);\r\n+            markNodeReuse<T extends Node>(context: NodeBuilderContext, range: T, location: Node | undefined) {\r\n+                return setTextRange(context, range, location);\r\n             },\r\n-            trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: SyntacticTypeNodeBuilderContext, node: T) {\r\n-                return trackExistingEntityName(node, context as NodeBuilderContext);\r\n+            trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: NodeBuilderContext, node: T) {\r\n+                return trackExistingEntityName(node, context);\r\n             },\r\n-            trackComputedName(context: SyntacticTypeNodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression) {\r\n-                trackComputedName(accessExpression, context.enclosingDeclaration, context as NodeBuilderContext);\r\n+            trackComputedName(context: NodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression) {\r\n+                trackComputedName(accessExpression, context.enclosingDeclaration, context);\r\n             },\r\n             getModuleSpecifierOverride(syntacticContext, parent, lit) {\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+                const context = syntacticContext;\r\n                 if (context.bundled || context.enclosingFile !== getSourceFileOfNode(lit)) {\r\n                     let name = lit.text;\r\n                     const originalName = name;\r\n",
        "                 }\r\n             },\r\n             canReuseTypeNode(context, typeNode) {\r\n-                return canReuseTypeNode(context as NodeBuilderContext, typeNode);\r\n+                return canReuseTypeNode(context, typeNode);\r\n             },\r\n-            canReuseTypeNodeAnnotation(syntacticContext: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean) {\r\n-                const context = syntacticContext as NodeBuilderContext;\r\n+            canReuseTypeNodeAnnotation(syntacticContext: NodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean) {\r\n+                const context = syntacticContext;\r\n                 if (context.enclosingDeclaration === undefined) return false;\r\n \r\n                 symbol ??= getSymbolOfDeclaration(node);\r\n"
    ],
    "src/compiler/expressionToTypeNode.ts": [
        " const failed: SyntacticResult = syntacticResult(/*type*/ undefined, /*reportFallback*/ true);\r\n \r\n /** @internal */\r\n-export function createSyntacticTypeNodeBuilder(\r\n+export function createSyntacticTypeNodeBuilder<C extends SyntacticTypeNodeBuilderContext>(\r\n     options: CompilerOptions,\r\n-    resolver: SyntacticTypeNodeBuilderResolver,\r\n-): SyntacticNodeBuilder {\r\n+    resolver: SyntacticTypeNodeBuilderResolver<C>,\r\n+): SyntacticNodeBuilder<C> {\r\n     const strictNullChecks = getStrictOptionValue(options, \"strictNullChecks\");\r\n \r\n     return {\r\n",
        "         serializeReturnTypeForSignature,\r\n         serializeTypeOfExpression,\r\n         serializeTypeOfAccessor,\r\n-        tryReuseExistingTypeNode(context: SyntacticTypeNodeBuilderContext, existing: TypeNode): TypeNode | undefined {\r\n+        tryReuseExistingTypeNode(context: C, existing: TypeNode): TypeNode | undefined {\r\n             if (!resolver.canReuseTypeNode(context, existing)) {\r\n                 return undefined;\r\n             }\r\n",
        "         },\r\n     };\r\n \r\n-    function reuseNode<T extends Node>(context: SyntacticTypeNodeBuilderContext, node: T, range?: Node): T;\r\n-    function reuseNode<T extends Node>(context: SyntacticTypeNodeBuilderContext, node: T | undefined, range?: Node): T | undefined;\r\n-    function reuseNode<T extends Node>(context: SyntacticTypeNodeBuilderContext, node: T | undefined, range: Node | undefined = node) {\r\n+    function reuseNode<T extends Node>(context: C, node: T, range?: Node): T;\r\n+    function reuseNode<T extends Node>(context: C, node: T | undefined, range?: Node): T | undefined;\r\n+    function reuseNode<T extends Node>(context: C, node: T | undefined, range: Node | undefined = node) {\r\n         return node === undefined ? undefined : resolver.markNodeReuse(context, node.flags & NodeFlags.Synthesized ? node : factory.cloneNode(node), range ?? node);\r\n     }\r\n-    function tryReuseExistingTypeNode(context: SyntacticTypeNodeBuilderContext, existing: TypeNode): TypeNode | undefined {\r\n+    function tryReuseExistingTypeNode(context: C, existing: TypeNode): TypeNode | undefined {\r\n         const { finalizeBoundary, startRecoveryScope, hadError, markError } = resolver.createRecoveryBoundary(context);\r\n         const transformed = visitNode(existing, visitExistingNodeTreeSymbols, isTypeNode);\r\n         if (!finalizeBoundary()) {\r\n",
        "         }\r\n     }\r\n \r\n-    function serializeExistingTypeNode(typeNode: TypeNode, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean): TypeNode;\r\n-    function serializeExistingTypeNode(typeNode: TypeNode | undefined, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean): TypeNode | undefined;\r\n-    function serializeExistingTypeNode(typeNode: TypeNode | undefined, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean): TypeNode | undefined {\r\n+    function serializeExistingTypeNode(typeNode: TypeNode, context: C, addUndefined?: boolean): TypeNode;\r\n+    function serializeExistingTypeNode(typeNode: TypeNode | undefined, context: C, addUndefined?: boolean): TypeNode | undefined;\r\n+    function serializeExistingTypeNode(typeNode: TypeNode | undefined, context: C, addUndefined?: boolean): TypeNode | undefined {\r\n         if (!typeNode) return undefined;\r\n         let result;\r\n         if (\r\n",
        "         }\r\n         return result;\r\n     }\r\n-    function serializeTypeAnnotationOfDeclaration(declaredType: TypeNode | undefined, context: SyntacticTypeNodeBuilderContext, node: Declaration, symbol: Symbol | undefined, requiresAddingUndefined?: boolean, useFallback = requiresAddingUndefined !== undefined) {\r\n+    function serializeTypeAnnotationOfDeclaration(declaredType: TypeNode | undefined, context: C, node: Declaration, symbol: Symbol | undefined, requiresAddingUndefined?: boolean, useFallback = requiresAddingUndefined !== undefined) {\r\n         if (!declaredType) return undefined;\r\n         if (!resolver.canReuseTypeNodeAnnotation(context, node, declaredType, symbol, requiresAddingUndefined)) {\r\n             // If we need to add undefined, can add undefined, and the resolver says we can reuse the type, we reuse the type\r\n",
        "         context.tracker.reportInferenceFallback(node);\r\n         return resolver.serializeExistingTypeNode(context, declaredType, requiresAddingUndefined) ?? factory.createKeywordTypeNode(SyntaxKind.AnyKeyword);\r\n     }\r\n-    function serializeExistingTypeNodeWithFallback(typeNode: TypeNode | undefined, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean, targetNode?: Node) {\r\n+    function serializeExistingTypeNodeWithFallback(typeNode: TypeNode | undefined, context: C, addUndefined?: boolean, targetNode?: Node) {\r\n         if (!typeNode) return undefined;\r\n         const result = serializeExistingTypeNode(typeNode, context, addUndefined);\r\n         if (result !== undefined) {\r\n",
        "         context.tracker.reportInferenceFallback(targetNode ?? typeNode);\r\n         return resolver.serializeExistingTypeNode(context, typeNode, addUndefined) ?? factory.createKeywordTypeNode(SyntaxKind.AnyKeyword);\r\n     }\r\n-    function serializeTypeOfAccessor(accessor: AccessorDeclaration, symbol: Symbol | undefined, context: SyntacticTypeNodeBuilderContext) {\r\n+    function serializeTypeOfAccessor(accessor: AccessorDeclaration, symbol: Symbol | undefined, context: C) {\r\n         return typeFromAccessor(accessor, symbol, context) ?? inferAccessorType(accessor, resolver.getAllAccessorDeclarations(accessor), context, symbol);\r\n     }\r\n \r\n-    function serializeTypeOfExpression(expr: Expression, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean, preserveLiterals?: boolean) {\r\n+    function serializeTypeOfExpression(expr: Expression, context: C, addUndefined?: boolean, preserveLiterals?: boolean) {\r\n         const result = typeFromExpression(expr, context, /*isConstContext*/ false, addUndefined, preserveLiterals);\r\n         return result.type !== undefined ? result.type : inferExpressionType(expr, context, result.reportFallback);\r\n     }\r\n-    function serializeTypeOfDeclaration(node: HasInferredType, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) {\r\n+    function serializeTypeOfDeclaration(node: HasInferredType, symbol: Symbol, context: C) {\r\n         switch (node.kind) {\r\n             case SyntaxKind.Parameter:\r\n             case SyntaxKind.JSDocParameterTag:\r\n",
        "         }\r\n     }\r\n \r\n-    function typeFromPropertyAssignment(node: PropertyAssignment | ShorthandPropertyAssignment, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) {\r\n+    function typeFromPropertyAssignment(node: PropertyAssignment | ShorthandPropertyAssignment, symbol: Symbol, context: C) {\r\n         const typeAnnotation = getEffectiveTypeAnnotationNode(node);\r\n         let result;\r\n         if (typeAnnotation && resolver.canReuseTypeNodeAnnotation(context, node, typeAnnotation, symbol)) {\r\n",
        "         }\r\n         return result ?? inferTypeOfDeclaration(node, symbol, context, /*reportFallback*/ false);\r\n     }\r\n-    function serializeReturnTypeForSignature(node: SignatureDeclaration | JSDocSignature, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) {\r\n+    function serializeReturnTypeForSignature(node: SignatureDeclaration | JSDocSignature, symbol: Symbol, context: C) {\r\n         switch (node.kind) {\r\n             case SyntaxKind.GetAccessor:\r\n                 return serializeTypeOfAccessor(node, symbol, context);\r\n",
        "         return accessorType;\r\n     }\r\n \r\n-    function typeFromAccessor(node: AccessorDeclaration, symbol: Symbol | undefined, context: SyntacticTypeNodeBuilderContext): TypeNode | undefined {\r\n+    function typeFromAccessor(node: AccessorDeclaration, symbol: Symbol | undefined, context: C): TypeNode | undefined {\r\n         const accessorDeclarations = resolver.getAllAccessorDeclarations(node);\r\n         const accessorType = getTypeAnnotationFromAllAccessorDeclarations(node, accessorDeclarations);\r\n         if (accessorType && !isTypePredicateNode(accessorType)) {\r\n",
        "         }\r\n         return undefined;\r\n     }\r\n-    function typeFromVariable(node: VariableDeclaration, symbol: Symbol, context: SyntacticTypeNodeBuilderContext): TypeNode | undefined {\r\n+    function typeFromVariable(node: VariableDeclaration, symbol: Symbol, context: C): TypeNode | undefined {\r\n         const declaredType = getEffectiveTypeAnnotationNode(node);\r\n         let resultType = failed;\r\n         if (declaredType) {\r\n",
        "         }\r\n         return resultType.type !== undefined ? resultType.type : inferTypeOfDeclaration(node, symbol, context, resultType.reportFallback);\r\n     }\r\n-    function typeFromParameter(node: ParameterDeclaration | JSDocParameterTag, symbol: Symbol | undefined, context: SyntacticTypeNodeBuilderContext): TypeNode | undefined {\r\n+    function typeFromParameter(node: ParameterDeclaration | JSDocParameterTag, symbol: Symbol | undefined, context: C): TypeNode | undefined {\r\n         const parent = node.parent;\r\n         if (parent.kind === SyntaxKind.SetAccessor) {\r\n             return serializeTypeOfAccessor(parent, /*symbol*/ undefined, context);\r\n",
        "     /**\r\n      * While expando poperies are errors in TSC, in JS we try to extract the type from the binary expression;\r\n      */\r\n-    function typeFromExpandoProperty(node: PropertyAccessExpression | BinaryExpression | ElementAccessExpression, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) {\r\n+    function typeFromExpandoProperty(node: PropertyAccessExpression | BinaryExpression | ElementAccessExpression, symbol: Symbol, context: C) {\r\n         const declaredType = getEffectiveTypeAnnotationNode(node);\r\n         let result;\r\n         if (declaredType) {\r\n",
        "         context.suppressReportInferenceFallback = oldSuppressReportInferenceFallback;\r\n         return resultType;\r\n     }\r\n-    function typeFromProperty(node: PropertyDeclaration | PropertySignature | JSDocPropertyTag, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) {\r\n+    function typeFromProperty(node: PropertyDeclaration | PropertySignature | JSDocPropertyTag, symbol: Symbol, context: C) {\r\n         const declaredType = getEffectiveTypeAnnotationNode(node);\r\n         const requiresAddingUndefined = resolver.requiresAddingImplicitUndefined(node, symbol, context.enclosingDeclaration);\r\n         let resultType = failed;\r\n",
        "     function inferTypeOfDeclaration(\r\n         node: HasInferredType | GetAccessorDeclaration | SetAccessorDeclaration,\r\n         symbol: Symbol | undefined,\r\n-        context: SyntacticTypeNodeBuilderContext,\r\n+        context: C,\r\n         reportFallback = true,\r\n     ) {\r\n         if (reportFallback) {\r\n",
        "         return resolver.serializeTypeOfDeclaration(context, node, symbol);\r\n     }\r\n \r\n-    function inferExpressionType(node: Expression, context: SyntacticTypeNodeBuilderContext, reportFallback = true, requiresAddingUndefined?: boolean) {\r\n+    function inferExpressionType(node: Expression, context: C, reportFallback = true, requiresAddingUndefined?: boolean) {\r\n         Debug.assert(!requiresAddingUndefined);\r\n         if (reportFallback) {\r\n             context.tracker.reportInferenceFallback(node);\r\n",
        "         return resolver.serializeTypeOfExpression(context, node) ?? factory.createKeywordTypeNode(SyntaxKind.AnyKeyword);\r\n     }\r\n \r\n-    function inferReturnTypeOfSignatureSignature(node: SignatureDeclaration | JSDocSignature, context: SyntacticTypeNodeBuilderContext, symbol: Symbol | undefined, reportFallback: boolean) {\r\n+    function inferReturnTypeOfSignatureSignature(node: SignatureDeclaration | JSDocSignature, context: C, symbol: Symbol | undefined, reportFallback: boolean) {\r\n         if (reportFallback) {\r\n             context.tracker.reportInferenceFallback(node);\r\n         }\r\n",
        "         return resolver.serializeReturnTypeForSignature(context, node, symbol) ?? factory.createKeywordTypeNode(SyntaxKind.AnyKeyword);\r\n     }\r\n \r\n-    function inferAccessorType(node: GetAccessorDeclaration | SetAccessorDeclaration, allAccessors: AllAccessorDeclarations, context: SyntacticTypeNodeBuilderContext, symbol: Symbol | undefined, reportFallback: boolean = true): TypeNode | undefined {\r\n+    function inferAccessorType(node: GetAccessorDeclaration | SetAccessorDeclaration, allAccessors: AllAccessorDeclarations, context: C, symbol: Symbol | undefined, reportFallback: boolean = true): TypeNode | undefined {\r\n         if (node.kind === SyntaxKind.GetAccessor) {\r\n             return createReturnFromSignature(node, symbol, context, reportFallback);\r\n         }\r\n",
        "         }\r\n     }\r\n \r\n-    function withNewScope<R>(context: SyntacticTypeNodeBuilderContext, node: IntroducesNewScopeNode | ConditionalTypeNode, fn: () => R) {\r\n+    function withNewScope<R>(context: C, node: IntroducesNewScopeNode | ConditionalTypeNode, fn: () => R) {\r\n         const cleanup = resolver.enterNewScope(context, node);\r\n         const result = fn();\r\n         cleanup();\r\n         return result;\r\n     }\r\n-    function typeFromTypeAssertion(expression: Expression, type: TypeNode, context: SyntacticTypeNodeBuilderContext, requiresAddingUndefined: boolean): SyntacticResult {\r\n+    function typeFromTypeAssertion(expression: Expression, type: TypeNode, context: C, requiresAddingUndefined: boolean): SyntacticResult {\r\n         if (isConstTypeReference(type)) {\r\n             return typeFromExpression(expression, context, /*isConstContext*/ true, requiresAddingUndefined);\r\n         }\r\n         return syntacticResult(serializeExistingTypeNodeWithFallback(type, context, requiresAddingUndefined));\r\n     }\r\n-    function typeFromExpression(node: Expression | JsxAttributeValue, context: SyntacticTypeNodeBuilderContext, isConstContext = false, requiresAddingUndefined = false, preserveLiterals = false): SyntacticResult {\r\n+    function typeFromExpression(node: Expression | JsxAttributeValue, context: C, isConstContext = false, requiresAddingUndefined = false, preserveLiterals = false): SyntacticResult {\r\n         switch (node.kind) {\r\n             case SyntaxKind.ParenthesizedExpression:\r\n                 if (isJSDocTypeAssertion(node)) {\r\n",
        "         }\r\n         return failed;\r\n     }\r\n-    function typeFromFunctionLikeExpression(fnNode: FunctionExpression | ArrowFunction, context: SyntacticTypeNodeBuilderContext) {\r\n+    function typeFromFunctionLikeExpression(fnNode: FunctionExpression | ArrowFunction, context: C) {\r\n         const returnType = createReturnFromSignature(fnNode, /*symbol*/ undefined, context);\r\n         const typeParameters = reuseTypeParameters(fnNode.typeParameters, context);\r\n         const parameters = fnNode.parameters.map(p => ensureParameter(p, context));\r\n",
        "             ),\r\n         );\r\n     }\r\n-    function canGetTypeFromArrayLiteral(arrayLiteral: ArrayLiteralExpression, context: SyntacticTypeNodeBuilderContext, isConstContext: boolean) {\r\n+    function canGetTypeFromArrayLiteral(arrayLiteral: ArrayLiteralExpression, context: C, isConstContext: boolean) {\r\n         if (!isConstContext) {\r\n             context.tracker.reportInferenceFallback(arrayLiteral);\r\n             return false;\r\n",
        "         }\r\n         return true;\r\n     }\r\n-    function typeFromArrayLiteral(arrayLiteral: ArrayLiteralExpression, context: SyntacticTypeNodeBuilderContext, isConstContext: boolean, requiresAddingUndefined: boolean): SyntacticResult {\r\n+    function typeFromArrayLiteral(arrayLiteral: ArrayLiteralExpression, context: C, isConstContext: boolean, requiresAddingUndefined: boolean): SyntacticResult {\r\n         if (!canGetTypeFromArrayLiteral(arrayLiteral, context, isConstContext)) {\r\n             if (requiresAddingUndefined || isDeclaration(walkUpParenthesizedExpressions(arrayLiteral).parent)) {\r\n                 return alreadyReported;\r\n",
        "         context.noInferenceFallback = oldNoInferenceFallback;\r\n         return notImplemented;\r\n     }\r\n-    function canGetTypeFromObjectLiteral(objectLiteral: ObjectLiteralExpression, context: SyntacticTypeNodeBuilderContext) {\r\n+    function canGetTypeFromObjectLiteral(objectLiteral: ObjectLiteralExpression, context: C) {\r\n         let result = true;\r\n         for (const prop of objectLiteral.properties) {\r\n             if (prop.flags & NodeFlags.ThisNodeHasError) {\r\n",
        "         }\r\n         return result;\r\n     }\r\n-    function typeFromObjectLiteral(objectLiteral: ObjectLiteralExpression, context: SyntacticTypeNodeBuilderContext, isConstContext: boolean, requiresAddingUndefined: boolean) {\r\n+    function typeFromObjectLiteral(objectLiteral: ObjectLiteralExpression, context: C, isConstContext: boolean, requiresAddingUndefined: boolean) {\r\n         if (!canGetTypeFromObjectLiteral(objectLiteral, context)) {\r\n             if (requiresAddingUndefined || isDeclaration(walkUpParenthesizedExpressions(objectLiteral).parent)) {\r\n                 return alreadyReported;\r\n",
        "         return notImplemented;\r\n     }\r\n \r\n-    function typeFromObjectLiteralPropertyAssignment(prop: PropertyAssignment, name: PropertyName, context: SyntacticTypeNodeBuilderContext, isConstContext: boolean) {\r\n+    function typeFromObjectLiteralPropertyAssignment(prop: PropertyAssignment, name: PropertyName, context: C, isConstContext: boolean) {\r\n         const modifiers = isConstContext ?\r\n             [factory.createModifier(SyntaxKind.ReadonlyKeyword)] :\r\n             [];\r\n",
        "         );\r\n     }\r\n \r\n-    function ensureParameter(p: ParameterDeclaration, context: SyntacticTypeNodeBuilderContext) {\r\n+    function ensureParameter(p: ParameterDeclaration, context: C) {\r\n         return factory.updateParameterDeclaration(\r\n             p,\r\n             /*modifiers*/ undefined,\r\n",
        "             /*initializer*/ undefined,\r\n         );\r\n     }\r\n-    function reuseTypeParameters(typeParameters: NodeArray<TypeParameterDeclaration> | undefined, context: SyntacticTypeNodeBuilderContext) {\r\n+    function reuseTypeParameters(typeParameters: NodeArray<TypeParameterDeclaration> | undefined, context: C) {\r\n         return typeParameters?.map(tp => {\r\n             const { node: tpName } = resolver.trackExistingEntityName(context, tp.name);\r\n             return factory.updateTypeParameterDeclaration(\r\n",
        "         });\r\n     }\r\n \r\n-    function typeFromObjectLiteralMethod(method: MethodDeclaration, name: PropertyName, context: SyntacticTypeNodeBuilderContext, isConstContext: boolean) {\r\n+    function typeFromObjectLiteralMethod(method: MethodDeclaration, name: PropertyName, context: C, isConstContext: boolean) {\r\n         const returnType = createReturnFromSignature(method, /*symbol*/ undefined, context);\r\n         const typeParameters = reuseTypeParameters(method.typeParameters, context);\r\n         const parameters = method.parameters.map(p => ensureParameter(p, context));\r\n",
        "             );\r\n         }\r\n     }\r\n-    function typeFromObjectLiteralAccessor(accessor: GetAccessorDeclaration | SetAccessorDeclaration, name: PropertyName, context: SyntacticTypeNodeBuilderContext) {\r\n+    function typeFromObjectLiteralAccessor(accessor: GetAccessorDeclaration | SetAccessorDeclaration, name: PropertyName, context: C) {\r\n         const allAccessors = resolver.getAllAccessorDeclarations(accessor);\r\n         const getAccessorType = allAccessors.getAccessor && getTypeAnnotationFromAccessor(allAccessors.getAccessor);\r\n         const setAccessorType = allAccessors.setAccessor && getTypeAnnotationFromAccessor(allAccessors.setAccessor);\r\n",
        "             return factory.createKeywordTypeNode(SyntaxKind.AnyKeyword);\r\n         }\r\n     }\r\n-    function typeFromPrimitiveLiteral(node: PrimitiveLiteral, baseType: KeywordTypeSyntaxKind, context: SyntacticTypeNodeBuilderContext, preserveLiterals: boolean, requiresAddingUndefined: boolean) {\r\n+    function typeFromPrimitiveLiteral(node: PrimitiveLiteral, baseType: KeywordTypeSyntaxKind, context: C, preserveLiterals: boolean, requiresAddingUndefined: boolean) {\r\n         let result;\r\n         if (preserveLiterals) {\r\n             if (node.kind === SyntaxKind.PrefixUnaryExpression && node.operator === SyntaxKind.PlusToken) {\r\n",
        "         return syntacticResult(addUndefinedIfNeeded(result, requiresAddingUndefined, node, context));\r\n     }\r\n \r\n-    function addUndefinedIfNeeded(node: TypeNode, addUndefined: boolean | undefined, owner: Node | undefined, context: SyntacticTypeNodeBuilderContext) {\r\n+    function addUndefinedIfNeeded(node: TypeNode, addUndefined: boolean | undefined, owner: Node | undefined, context: C) {\r\n         const parentDeclaration = owner && walkUpParenthesizedExpressions(owner).parent;\r\n         const optionalDeclaration = parentDeclaration && isDeclaration(parentDeclaration) && isOptionalDeclaration(parentDeclaration);\r\n         if (!strictNullChecks || !(addUndefined || optionalDeclaration)) return node;\r\n",
        "         return false;\r\n     }\r\n \r\n-    function createReturnFromSignature(fn: SignatureDeclaration | JSDocSignature, symbol: Symbol | undefined, context: SyntacticTypeNodeBuilderContext, reportFallback: boolean = true): TypeNode {\r\n+    function createReturnFromSignature(fn: SignatureDeclaration | JSDocSignature, symbol: Symbol | undefined, context: C, reportFallback: boolean = true): TypeNode {\r\n         let returnType = failed;\r\n         const returnTypeNode = isJSDocConstructSignature(fn) ? getEffectiveTypeAnnotationNode(fn.parameters[0]!) : getEffectiveReturnTypeNode(fn);\r\n         if (returnTypeNode) {\r\n",
        "         return returnType.type !== undefined ? returnType.type : inferReturnTypeOfSignatureSignature(fn, context, symbol, reportFallback && returnType.reportFallback && !returnTypeNode);\r\n     }\r\n \r\n-    function typeFromSingleReturnExpression(declaration: FunctionLikeDeclaration | undefined, context: SyntacticTypeNodeBuilderContext): SyntacticResult {\r\n+    function typeFromSingleReturnExpression(declaration: FunctionLikeDeclaration | undefined, context: C): SyntacticResult {\r\n         let candidateExpr: Expression | undefined;\r\n         if (declaration && !nodeIsMissing(declaration.body)) {\r\n             const flags = getFunctionFlags(declaration);\r\n"
    ],
    "src/compiler/types.ts": [
        " }\r\n \r\n /** @internal */\r\n-export interface SyntacticTypeNodeBuilderResolver {\r\n+export interface SyntacticTypeNodeBuilderResolver<C extends SyntacticTypeNodeBuilderContext> {\r\n     isOptionalParameter(p: ParameterDeclaration): boolean;\r\n     isUndefinedIdentifierExpression(name: Identifier): boolean;\r\n     isExpandoFunctionDeclaration(name: FunctionDeclaration | VariableDeclaration): boolean;\r\n     getAllAccessorDeclarations(declaration: AccessorDeclaration): AllAccessorDeclarations;\r\n     requiresAddingImplicitUndefined(declaration: ParameterDeclaration | PropertySignature | JSDocParameterTag | JSDocPropertyTag | PropertyDeclaration, symbol: Symbol | undefined, enclosingDeclaration: Node | undefined): boolean;\r\n     isDefinitelyReferenceToGlobalSymbolObject(node: Node): boolean;\r\n-    isEntityNameVisible(context: SyntacticTypeNodeBuilderContext, entityName: EntityNameOrEntityNameExpression, shouldComputeAliasToMakeVisible?: boolean): SymbolVisibilityResult;\r\n-    serializeExistingTypeNode(context: SyntacticTypeNodeBuilderContext, node: TypeNode, addUndefined?: boolean): TypeNode | undefined;\r\n-    serializeReturnTypeForSignature(context: SyntacticTypeNodeBuilderContext, signatureDeclaration: SignatureDeclaration | JSDocSignature, symbol: Symbol | undefined): TypeNode | undefined;\r\n-    serializeTypeOfExpression(context: SyntacticTypeNodeBuilderContext, expr: Expression): TypeNode;\r\n-    serializeTypeOfDeclaration(context: SyntacticTypeNodeBuilderContext, node: HasInferredType | GetAccessorDeclaration | SetAccessorDeclaration, symbol: Symbol | undefined): TypeNode | undefined;\r\n-    serializeNameOfParameter(context: SyntacticTypeNodeBuilderContext, parameter: ParameterDeclaration): BindingName | string;\r\n-    serializeTypeName(context: SyntacticTypeNodeBuilderContext, node: EntityName, isTypeOf?: boolean, typeArguments?: readonly TypeNode[]): TypeNode | undefined;\r\n-    serializeEntityName(context: SyntacticTypeNodeBuilderContext, node: EntityNameExpression): Expression | undefined;\r\n-    getJsDocPropertyOverride(context: SyntacticTypeNodeBuilderContext, jsDocTypeLiteral: JSDocTypeLiteral, jsDocProperty: JSDocPropertyLikeTag): TypeNode | undefined;\r\n-    enterNewScope(context: SyntacticTypeNodeBuilderContext, node: IntroducesNewScopeNode | ConditionalTypeNode): () => void;\r\n-    markNodeReuse<T extends Node>(context: SyntacticTypeNodeBuilderContext, range: T, location: Node | undefined): T;\r\n-    trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: SyntacticTypeNodeBuilderContext, node: T): { introducesError: boolean; node: T; };\r\n-    trackComputedName(context: SyntacticTypeNodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression): void;\r\n+    isEntityNameVisible(context: C, entityName: EntityNameOrEntityNameExpression, shouldComputeAliasToMakeVisible?: boolean): SymbolVisibilityResult;\r\n+    serializeExistingTypeNode(context: C, node: TypeNode, addUndefined?: boolean): TypeNode | undefined;\r\n+    serializeReturnTypeForSignature(context: C, signatureDeclaration: SignatureDeclaration | JSDocSignature, symbol: Symbol | undefined): TypeNode | undefined;\r\n+    serializeTypeOfExpression(context: C, expr: Expression): TypeNode;\r\n+    serializeTypeOfDeclaration(context: C, node: HasInferredType | GetAccessorDeclaration | SetAccessorDeclaration, symbol: Symbol | undefined): TypeNode | undefined;\r\n+    serializeNameOfParameter(context: C, parameter: ParameterDeclaration): BindingName | string;\r\n+    serializeTypeName(context: C, node: EntityName, isTypeOf?: boolean, typeArguments?: readonly TypeNode[]): TypeNode | undefined;\r\n+    serializeEntityName(context: C, node: EntityNameExpression): Expression | undefined;\r\n+    getJsDocPropertyOverride(context: C, jsDocTypeLiteral: JSDocTypeLiteral, jsDocProperty: JSDocPropertyLikeTag): TypeNode | undefined;\r\n+    enterNewScope(context: C, node: IntroducesNewScopeNode | ConditionalTypeNode): () => void;\r\n+    markNodeReuse<T extends Node>(context: C, range: T, location: Node | undefined): T;\r\n+    trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: C, node: T): { introducesError: boolean; node: T; };\r\n+    trackComputedName(context: C, accessExpression: EntityNameOrEntityNameExpression): void;\r\n     evaluateEntityNameExpression(expression: EntityNameExpression): EvaluatorResult;\r\n-    getModuleSpecifierOverride(context: SyntacticTypeNodeBuilderContext, parent: ImportTypeNode, lit: StringLiteral): string | undefined;\r\n-    canReuseTypeNode(context: SyntacticTypeNodeBuilderContext, existing: TypeNode): boolean;\r\n-    canReuseTypeNodeAnnotation(context: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean): boolean;\r\n-    shouldRemoveDeclaration(context: SyntacticTypeNodeBuilderContext, node: DynamicNamedDeclaration): boolean;\r\n+    getModuleSpecifierOverride(context: C, parent: ImportTypeNode, lit: StringLiteral): string | undefined;\r\n+    canReuseTypeNode(context: C, existing: TypeNode): boolean;\r\n+    canReuseTypeNodeAnnotation(context: C, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean): boolean;\r\n+    shouldRemoveDeclaration(context: C, node: DynamicNamedDeclaration): boolean;\r\n     hasLateBindableName(node: Declaration): node is LateBoundDeclaration | LateBoundBinaryExpressionDeclaration;\r\n-    createRecoveryBoundary(context: SyntacticTypeNodeBuilderContext): {\r\n+    createRecoveryBoundary(context: C): {\r\n         startRecoveryScope(): () => void;\r\n         finalizeBoundary(): boolean;\r\n         markError(): void;\r\n",
        " }\r\n \r\n /** @internal */\r\n-export interface SyntacticNodeBuilder {\r\n-    serializeTypeOfDeclaration: (node: HasInferredType, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\r\n-    serializeReturnTypeForSignature: (signature: SignatureDeclaration | JSDocSignature, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\r\n-    serializeTypeOfExpression: (expr: Expression | JsxAttributeValue, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean, preserveLiterals?: boolean) => TypeNode;\r\n-    tryReuseExistingTypeNode: (context: SyntacticTypeNodeBuilderContext, existing: TypeNode) => TypeNode | undefined;\r\n-    serializeTypeOfAccessor: (accessor: AccessorDeclaration, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\r\n+export interface SyntacticNodeBuilder<C extends SyntacticTypeNodeBuilderContext> {\r\n+    serializeTypeOfDeclaration: (node: HasInferredType, symbol: Symbol, context: C) => TypeNode | undefined;\r\n+    serializeReturnTypeForSignature: (signature: SignatureDeclaration | JSDocSignature, symbol: Symbol, context: C) => TypeNode | undefined;\r\n+    serializeTypeOfExpression: (expr: Expression | JsxAttributeValue, context: C, addUndefined?: boolean, preserveLiterals?: boolean) => TypeNode;\r\n+    tryReuseExistingTypeNode: (context: C, existing: TypeNode) => TypeNode | undefined;\r\n+    serializeTypeOfAccessor: (accessor: AccessorDeclaration, symbol: Symbol, context: C) => TypeNode | undefined;\r\n }\r\n \r\n /** @internal */\r\n"
    ]
};
// Each character is outside all planned edit spans. The constraint fixture is GW.
const mutations = [
  {
    "key": "cast in shouldRemoveDeclaration",
    "file": "src/compiler/checker.ts",
    "anchor": "return !((context as NodeBuilderContext).internalFlags & InternalNodeBuilderFlags.AllowUnresolvedNames && isEntityNameExpression(node.name.expression) && checkComputedPropertyName(node.name).flags & TypeFlags.Any);",
    "offset": 41,
    "old": "i",
    "replacement": "k"
  },
  {
    "key": "cast in createRecoveryBoundary",
    "file": "src/compiler/checker.ts",
    "anchor": "return createRecoveryBoundary(context as NodeBuilderContext);",
    "offset": 7,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in serializeExistingTypeNode",
    "file": "src/compiler/checker.ts",
    "anchor": "return serializeExistingTypeNode(context as NodeBuilderContext, typeNode, !!addUndefined);",
    "offset": 7,
    "old": "s",
    "replacement": "k"
  },
  {
    "key": "cast in serializeReturnTypeForSignature",
    "file": "src/compiler/checker.ts",
    "anchor": "serializeReturnTypeForSignature(syntacticContext, signatureDeclaration, symbol) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const signature = getSignatureFromDeclaration(signatureDeclaration);\r\n                symbol ??= getSymbolOfDeclaration(signatureDeclaration);\r\n                const returnType = context.enclosingSymbolTypes.get(getSymbolId(symbol)) ?? instantiateType(getReturnTypeOfSignature(signature), context.mapper);\r\n                return serializeInferredReturnTypeForSignature(context, signature, returnType);\r\n            }",
    "offset": 105,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in serializeTypeOfExpression",
    "file": "src/compiler/checker.ts",
    "anchor": "serializeTypeOfExpression(syntacticContext, expr) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const type = instantiateType(getWidenedType(getRegularTypeOfExpression(expr)), context.mapper);\r\n                return typeToTypeNodeHelper(type, context);\r\n            }",
    "offset": 75,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in serializeTypeOfDeclaration",
    "file": "src/compiler/checker.ts",
    "anchor": "serializeTypeOfDeclaration(syntacticContext, declaration, symbol) {\r\n                // Get type of the symbol if this is the valid symbol otherwise get type at location\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                symbol ??= getSymbolOfDeclaration(declaration);\r\n                let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\r\n                if (type === undefined) {\r\n                    type = symbol.flags & SymbolFlags.Accessor && declaration.kind === SyntaxKind.SetAccessor ? instantiateType(getWriteTypeOfSymbol(symbol), context.mapper) :\r\n                        symbol && !(symbol.flags & (SymbolFlags.TypeLiteral | SymbolFlags.Signature))\r\n                        ? instantiateType(getWidenedLiteralType(getTypeOfSymbol(symbol)), context.mapper)\r\n                        : errorType;\r\n                }\r\n                const addUndefinedForParameter = declaration && (isParameter(declaration) || isJSDocParameterTag(declaration)) && requiresAddingImplicitUndefined(declaration, context.enclosingDeclaration);\r\n                if (addUndefinedForParameter) {\r\n                    type = getOptionalType(type);\r\n                }\r\n                return serializeInferredTypeForDeclaration(symbol, context, type);\r\n            }",
    "offset": 193,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in serializeNameOfParameter",
    "file": "src/compiler/checker.ts",
    "anchor": "return parameterToParameterDeclarationName(getSymbolOfDeclaration(parameter), parameter, context as NodeBuilderContext);",
    "offset": 7,
    "old": "p",
    "replacement": "k"
  },
  {
    "key": "cast in serializeEntityName",
    "file": "src/compiler/checker.ts",
    "anchor": "serializeEntityName(syntacticContext, node) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const symbol = getSymbolAtLocation(node, /*ignoreErrors*/ true);\r\n                if (!symbol) return undefined;\r\n                if (!isValueSymbolAccessible(symbol, context.enclosingDeclaration)) return undefined;\r\n                return symbolToExpression(symbol, context, SymbolFlags.Value | SymbolFlags.ExportValue);\r\n            }",
    "offset": 69,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in serializeTypeName",
    "file": "src/compiler/checker.ts",
    "anchor": "return serializeTypeName(context as NodeBuilderContext, node, isTypeOf, typeArguments);",
    "offset": 7,
    "old": "s",
    "replacement": "k"
  },
  {
    "key": "cast in getJsDocPropertyOverride",
    "file": "src/compiler/checker.ts",
    "anchor": "getJsDocPropertyOverride(syntacticContext, jsDocTypeLiteral, jsDocProperty) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const name = isIdentifier(jsDocProperty.name) ? jsDocProperty.name : jsDocProperty.name.right;\r\n                const typeViaParent = getTypeOfPropertyOfType(getTypeFromTypeNode(context, jsDocTypeLiteral), name.escapedText);\r\n                const overrideTypeNode = typeViaParent && jsDocProperty.typeExpression && getTypeFromTypeNode(context, jsDocProperty.typeExpression.type) !== typeViaParent ? typeToTypeNodeHelper(typeViaParent, context) : undefined;\r\n                return overrideTypeNode;\r\n            }",
    "offset": 101,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in enterNewScope",
    "file": "src/compiler/checker.ts",
    "anchor": "return enterNewScope(context as NodeBuilderContext, node, signature.parameters, signature.typeParameters);",
    "offset": 7,
    "old": "e",
    "replacement": "k"
  },
  {
    "key": "cast in enterNewScope 2",
    "file": "src/compiler/checker.ts",
    "anchor": "return enterNewScope(context as NodeBuilderContext, node, /*expandedParams*/ undefined, typeParameters);",
    "offset": 7,
    "old": "e",
    "replacement": "k"
  },
  {
    "key": "cast in markNodeReuse",
    "file": "src/compiler/checker.ts",
    "anchor": "return setTextRange(context as NodeBuilderContext, range, location);",
    "offset": 7,
    "old": "s",
    "replacement": "k"
  },
  {
    "key": "cast in trackExistingEntityName",
    "file": "src/compiler/checker.ts",
    "anchor": "return trackExistingEntityName(node, context as NodeBuilderContext);",
    "offset": 7,
    "old": "t",
    "replacement": "k"
  },
  {
    "key": "cast in trackComputedName",
    "file": "src/compiler/checker.ts",
    "anchor": "trackComputedName(accessExpression, context.enclosingDeclaration, context as NodeBuilderContext);",
    "offset": 0,
    "old": "t",
    "replacement": "k"
  },
  {
    "key": "cast in getModuleSpecifierOverride",
    "file": "src/compiler/checker.ts",
    "anchor": "getModuleSpecifierOverride(syntacticContext, parent, lit) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                if (context.bundled || context.enclosingFile !== getSourceFileOfNode(lit)) {\r\n                    let name = lit.text;\r\n                    const originalName = name;\r\n                    const nodeSymbol = getNodeLinks(parent).resolvedSymbol;\r\n                    const meaning = parent.isTypeOf ? SymbolFlags.Value : SymbolFlags.Type;\r\n                    const parentSymbol = nodeSymbol\r\n                        && isSymbolAccessible(nodeSymbol, context.enclosingDeclaration, meaning, /*shouldComputeAliasesToMakeVisible*/ false).accessibility === SymbolAccessibility.Accessible\r\n                        && lookupSymbolChain(nodeSymbol, context, meaning, /*yieldModuleSymbol*/ true)[0];\r\n                    if (parentSymbol && isExternalModuleSymbol(parentSymbol)) {\r\n                        name = getSpecifierForModuleSymbol(parentSymbol, context);\r\n                    }\r\n                    else {\r\n                        const targetFile = getExternalModuleFileFromDeclaration(parent);\r\n                        if (targetFile) {\r\n                            name = getSpecifierForModuleSymbol(targetFile.symbol, context);\r\n                        }\r\n                    }\r\n                    if (name.includes(\"/node_modules/\")) {\r\n                        context.encounteredError = true;\r\n                        if (context.tracker.reportLikelyUnsafeImportRequiredError) {\r\n                            context.tracker.reportLikelyUnsafeImportRequiredError(name, nodeSymbol ? unescapeLeadingUnderscores(nodeSymbol.escapedName) : undefined);\r\n                        }\r\n                    }\r\n                    if (name !== originalName) {\r\n                        return name;\r\n                    }\r\n                }\r\n            }",
    "offset": 83,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in canReuseTypeNode",
    "file": "src/compiler/checker.ts",
    "anchor": "return canReuseTypeNode(context as NodeBuilderContext, typeNode);",
    "offset": 7,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "cast in canReuseTypeNodeAnnotation",
    "file": "src/compiler/checker.ts",
    "anchor": "canReuseTypeNodeAnnotation(syntacticContext: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                if (context.enclosingDeclaration === undefined) return false;\r\n\r\n                symbol ??= getSymbolOfDeclaration(node);\r\n                let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\r\n                if (type === undefined) {\r\n                    if (symbol.flags & SymbolFlags.Accessor) {\r\n                        type = node.kind === SyntaxKind.SetAccessor ? getWriteTypeOfSymbol(symbol) : getTypeOfAccessors(symbol);\r\n                    }\r\n                    else if (isValueSignatureDeclaration(node)) {\r\n                        type = getReturnTypeOfSignature(getSignatureFromDeclaration(node));\r\n                    }\r\n                    else {\r\n                        type = getTypeOfSymbol(symbol);\r\n                    }\r\n                }\r\n                let annotationType = getTypeFromTypeNodeWithoutContext(existing);\r\n                if (isErrorType(annotationType)) {\r\n                    // allow \"reusing\" type nodes that resolve to error types\r\n                    // those can't truly be reused but it prevents cascading errors in isolatedDeclarations\r\n                    // for source with errors there is no guarantee to emit correct code anyway\r\n                    return true;\r\n                }\r\n                if (requiresAddingUndefined && annotationType) {\r\n                    annotationType = addOptionality(annotationType, !isParameter(node));\r\n                }\r\n                return !!annotationType && typeNodeIsEquivalentToType(node, type, annotationType) && existingTypeNodeIsNotReferenceOrIsReferenceWithCompatibleTypeArgumentCount(existing, type);\r\n            }",
    "offset": 205,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "createSyntacticTypeNodeBuilder",
    "file": "src/compiler/expressionToTypeNode.ts",
    "anchor": "    options: CompilerOptions,\r\n",
    "offset": 4,
    "old": "o",
    "replacement": "k"
  },
  {
    "key": "SyntacticTypeNodeBuilderResolver",
    "file": "src/compiler/types.ts",
    "anchor": "export interface SyntacticTypeNodeBuilderResolver {\r\n    isOptionalParameter(p: ParameterDeclaration): boolean;\r\n    isUndefinedIdentifierExpression(name: Identifier): boolean;\r\n    isExpandoFunctionDeclaration(name: FunctionDeclaration | VariableDeclaration): boolean;\r\n    getAllAccessorDeclarations(declaration: AccessorDeclaration): AllAccessorDeclarations;\r\n    requiresAddingImplicitUndefined(declaration: ParameterDeclaration | PropertySignature | JSDocParameterTag | JSDocPropertyTag | PropertyDeclaration, symbol: Symbol | undefined, enclosingDeclaration: Node | undefined): boolean;\r\n    isDefinitelyReferenceToGlobalSymbolObject(node: Node): boolean;\r\n    isEntityNameVisible(context: SyntacticTypeNodeBuilderContext, entityName: EntityNameOrEntityNameExpression, shouldComputeAliasToMakeVisible?: boolean): SymbolVisibilityResult;\r\n    serializeExistingTypeNode(context: SyntacticTypeNodeBuilderContext, node: TypeNode, addUndefined?: boolean): TypeNode | undefined;\r\n    serializeReturnTypeForSignature(context: SyntacticTypeNodeBuilderContext, signatureDeclaration: SignatureDeclaration | JSDocSignature, symbol: Symbol | undefined): TypeNode | undefined;\r\n    serializeTypeOfExpression(context: SyntacticTypeNodeBuilderContext, expr: Expression): TypeNode;\r\n    serializeTypeOfDeclaration(context: SyntacticTypeNodeBuilderContext, node: HasInferredType | GetAccessorDeclaration | SetAccessorDeclaration, symbol: Symbol | undefined): TypeNode | undefined;\r\n    serializeNameOfParameter(context: SyntacticTypeNodeBuilderContext, parameter: ParameterDeclaration): BindingName | string;\r\n    serializeTypeName(context: SyntacticTypeNodeBuilderContext, node: EntityName, isTypeOf?: boolean, typeArguments?: readonly TypeNode[]): TypeNode | undefined;\r\n    serializeEntityName(context: SyntacticTypeNodeBuilderContext, node: EntityNameExpression): Expression | undefined;\r\n    getJsDocPropertyOverride(context: SyntacticTypeNodeBuilderContext, jsDocTypeLiteral: JSDocTypeLiteral, jsDocProperty: JSDocPropertyLikeTag): TypeNode | undefined;\r\n    enterNewScope(context: SyntacticTypeNodeBuilderContext, node: IntroducesNewScopeNode | ConditionalTypeNode): () => void;\r\n    markNodeReuse<T extends Node>(context: SyntacticTypeNodeBuilderContext, range: T, location: Node | undefined): T;\r\n    trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: SyntacticTypeNodeBuilderContext, node: T): { introducesError: boolean; node: T; };\r\n    trackComputedName(context: SyntacticTypeNodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression): void;\r\n    evaluateEntityNameExpression(expression: EntityNameExpression): EvaluatorResult;\r\n    getModuleSpecifierOverride(context: SyntacticTypeNodeBuilderContext, parent: ImportTypeNode, lit: StringLiteral): string | undefined;\r\n    canReuseTypeNode(context: SyntacticTypeNodeBuilderContext, existing: TypeNode): boolean;\r\n    canReuseTypeNodeAnnotation(context: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean): boolean;\r\n    shouldRemoveDeclaration(context: SyntacticTypeNodeBuilderContext, node: DynamicNamedDeclaration): boolean;\r\n    hasLateBindableName(node: Declaration): node is LateBoundDeclaration | LateBoundBinaryExpressionDeclaration;\r\n    createRecoveryBoundary(context: SyntacticTypeNodeBuilderContext): {\r\n        startRecoveryScope(): () => void;\r\n        finalizeBoundary(): boolean;\r\n        markError(): void;\r\n        hadError(): boolean;\r\n    };\r\n}",
    "offset": 57,
    "old": "i",
    "replacement": "k"
  },
  {
    "key": "SyntacticNodeBuilder",
    "file": "src/compiler/types.ts",
    "anchor": "export interface SyntacticNodeBuilder {\r\n    serializeTypeOfDeclaration: (node: HasInferredType, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\r\n    serializeReturnTypeForSignature: (signature: SignatureDeclaration | JSDocSignature, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\r\n    serializeTypeOfExpression: (expr: Expression | JsxAttributeValue, context: SyntacticTypeNodeBuilderContext, addUndefined?: boolean, preserveLiterals?: boolean) => TypeNode;\r\n    tryReuseExistingTypeNode: (context: SyntacticTypeNodeBuilderContext, existing: TypeNode) => TypeNode | undefined;\r\n    serializeTypeOfAccessor: (accessor: AccessorDeclaration, symbol: Symbol, context: SyntacticTypeNodeBuilderContext) => TypeNode | undefined;\r\n}",
    "offset": 45,
    "old": "s",
    "replacement": "k"
  },
  {
    "key": "SyntacticTypeNodeBuilderContext",
    "file": "src/compiler/types.ts",
    "anchor": "export interface SyntacticTypeNodeBuilderContext {\r\n    flags: NodeBuilderFlags;\r\n    readonly tracker: Required<Pick<SymbolTracker, \"reportInferenceFallback\">>;\r\n    enclosingFile: SourceFile | undefined;\r\n    enclosingDeclaration: Node | undefined;\r\n    approximateLength: number;\r\n    noInferenceFallback?: boolean | undefined;\r\n    suppressReportInferenceFallback: boolean;\r\n}",
    "offset": 86,
    "old": "readonly ",
    "replacement": ""
  },
  {
    "key": "NodeBuilderContext",
    "file": "src/compiler/checker.ts",
    "anchor": "interface NodeBuilderContext extends SyntacticTypeNodeBuilderContext {\r\n    enclosingDeclaration: Node | undefined;\r\n    /**\r\n     * `enclosingFile` is generated from the initial `enclosingDeclaration` and\r\n     * is used to ensure text ranges for generated nodes are not set based on nodes from outside\r\n     * the original input's containing file. Checking the `enclosingDeclaration` at the time of\r\n     * `setTextRange` is not sufficient, as the `enclosingDeclaration` is modified by the node builder\r\n     * as it decends into some types as a shortcut to making certain scopes visible, and may be modified\r\n     * into a declaration in a different file from the original input `enclosingDeclaration`!\r\n     */\r\n    enclosingFile: SourceFile | undefined;\r\n    flags: NodeBuilderFlags;\r\n    internalFlags: InternalNodeBuilderFlags;\r\n    tracker: SymbolTrackerImpl;\r\n    /* Maximum depth we're allowed to expand names. */\r\n    readonly maxExpansionDepth: number;\r\n    /* Maximum length before we truncate the output. */\r\n    readonly maxTruncationLength: number;\r\n\r\n    // State\r\n    encounteredError: boolean;\r\n    reportedDiagnostic: boolean;\r\n    trackedSymbols: TrackedSymbol[] | undefined;\r\n    visitedTypes: Set<number> | undefined;\r\n    symbolDepth: Map<string, number> | undefined;\r\n    inferTypeParameters: TypeParameter[] | undefined;\r\n    approximateLength: number;\r\n    truncating: boolean;\r\n    mustCreateTypeParameterSymbolList: boolean;\r\n    typeParameterSymbolList: Set<number> | undefined;\r\n    mustCreateTypeParametersNamesLookups: boolean;\r\n    typeParameterNames: Map<TypeId, Identifier> | undefined;\r\n    typeParameterNamesByText: Set<string> | undefined;\r\n    typeParameterNamesByTextNextNameCount: Map<string, number> | undefined;\r\n    usedSymbolNames: Set<string> | undefined;\r\n    remappedSymbolNames: Map<SymbolId, string> | undefined;\r\n    remappedSymbolReferences: Map<SymbolId, Symbol> | undefined;\r\n    enclosingSymbolTypes: Map<SymbolId, Type>;\r\n    reverseMappedStack: ReverseMappedSymbol[] | undefined;\r\n    bundled: boolean;\r\n    mapper: TypeMapper | undefined;\r\n    /* How many levels of nested names we have expanded so far. */\r\n    depth: number;\r\n    suppressReportInferenceFallback: boolean;\r\n    typeStack: number[];\r\n\r\n    // Output\r\n    out: WriterContextOut;\r\n}",
    "offset": 76,
    "old": "e",
    "replacement": "k"
  },
  {
    "key": "syntacticBuilderResolver",
    "file": "src/compiler/checker.ts",
    "anchor": "const syntacticBuilderResolver: SyntacticTypeNodeBuilderResolver = {\r\n            evaluateEntityNameExpression,\r\n            isExpandoFunctionDeclaration,\r\n            hasLateBindableName,\r\n            shouldRemoveDeclaration(context: SyntacticTypeNodeBuilderContext, node: DynamicNamedDeclaration) {\r\n                return !((context as NodeBuilderContext).internalFlags & InternalNodeBuilderFlags.AllowUnresolvedNames && isEntityNameExpression(node.name.expression) && checkComputedPropertyName(node.name).flags & TypeFlags.Any);\r\n            },\r\n            createRecoveryBoundary(context) {\r\n                return createRecoveryBoundary(context as NodeBuilderContext);\r\n            },\r\n            isDefinitelyReferenceToGlobalSymbolObject,\r\n            getAllAccessorDeclarations: getAllAccessorDeclarationsForDeclaration,\r\n            requiresAddingImplicitUndefined(declaration: ParameterDeclaration | JSDocParameterTag | PropertyDeclaration | PropertySignature | JSDocPropertyTag, symbol: Symbol | undefined, enclosingDeclaration: Node | undefined): boolean {\r\n                switch (declaration.kind) {\r\n                    case SyntaxKind.PropertyDeclaration:\r\n                    case SyntaxKind.PropertySignature:\r\n                    case SyntaxKind.JSDocPropertyTag:\r\n                        symbol ??= getSymbolOfDeclaration(declaration);\r\n                        const type = getTypeOfSymbol(symbol);\r\n                        return !!(symbol.flags & SymbolFlags.Property && symbol.flags & SymbolFlags.Optional && isOptionalDeclaration(declaration) && (symbol as MappedSymbol).links?.mappedType && containsNonMissingUndefinedType(type));\r\n                    case SyntaxKind.Parameter:\r\n                    case SyntaxKind.JSDocParameterTag:\r\n                        return requiresAddingImplicitUndefined(declaration, enclosingDeclaration);\r\n                    default:\r\n                        Debug.assertNever(declaration);\r\n                }\r\n            },\r\n            isOptionalParameter,\r\n            isUndefinedIdentifierExpression(node: Identifier) {\r\n                return getSymbolAtLocation(node) === undefinedSymbol;\r\n            },\r\n            isEntityNameVisible(context, entityName, shouldComputeAliasToMakeVisible) {\r\n                return isEntityNameVisible(entityName, context.enclosingDeclaration!, shouldComputeAliasToMakeVisible);\r\n            },\r\n            serializeExistingTypeNode(context, typeNode, addUndefined) {\r\n                return serializeExistingTypeNode(context as NodeBuilderContext, typeNode, !!addUndefined);\r\n            },\r\n            serializeReturnTypeForSignature(syntacticContext, signatureDeclaration, symbol) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const signature = getSignatureFromDeclaration(signatureDeclaration);\r\n                symbol ??= getSymbolOfDeclaration(signatureDeclaration);\r\n                const returnType = context.enclosingSymbolTypes.get(getSymbolId(symbol)) ?? instantiateType(getReturnTypeOfSignature(signature), context.mapper);\r\n                return serializeInferredReturnTypeForSignature(context, signature, returnType);\r\n            },\r\n            serializeTypeOfExpression(syntacticContext, expr) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const type = instantiateType(getWidenedType(getRegularTypeOfExpression(expr)), context.mapper);\r\n                return typeToTypeNodeHelper(type, context);\r\n            },\r\n            serializeTypeOfDeclaration(syntacticContext, declaration, symbol) {\r\n                // Get type of the symbol if this is the valid symbol otherwise get type at location\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                symbol ??= getSymbolOfDeclaration(declaration);\r\n                let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\r\n                if (type === undefined) {\r\n                    type = symbol.flags & SymbolFlags.Accessor && declaration.kind === SyntaxKind.SetAccessor ? instantiateType(getWriteTypeOfSymbol(symbol), context.mapper) :\r\n                        symbol && !(symbol.flags & (SymbolFlags.TypeLiteral | SymbolFlags.Signature))\r\n                        ? instantiateType(getWidenedLiteralType(getTypeOfSymbol(symbol)), context.mapper)\r\n                        : errorType;\r\n                }\r\n                const addUndefinedForParameter = declaration && (isParameter(declaration) || isJSDocParameterTag(declaration)) && requiresAddingImplicitUndefined(declaration, context.enclosingDeclaration);\r\n                if (addUndefinedForParameter) {\r\n                    type = getOptionalType(type);\r\n                }\r\n                return serializeInferredTypeForDeclaration(symbol, context, type);\r\n            },\r\n            serializeNameOfParameter(context, parameter) {\r\n                return parameterToParameterDeclarationName(getSymbolOfDeclaration(parameter), parameter, context as NodeBuilderContext);\r\n            },\r\n            serializeEntityName(syntacticContext, node) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const symbol = getSymbolAtLocation(node, /*ignoreErrors*/ true);\r\n                if (!symbol) return undefined;\r\n                if (!isValueSymbolAccessible(symbol, context.enclosingDeclaration)) return undefined;\r\n                return symbolToExpression(symbol, context, SymbolFlags.Value | SymbolFlags.ExportValue);\r\n            },\r\n            serializeTypeName(context, node, isTypeOf, typeArguments) {\r\n                return serializeTypeName(context as NodeBuilderContext, node, isTypeOf, typeArguments);\r\n            },\r\n            getJsDocPropertyOverride(syntacticContext, jsDocTypeLiteral, jsDocProperty) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                const name = isIdentifier(jsDocProperty.name) ? jsDocProperty.name : jsDocProperty.name.right;\r\n                const typeViaParent = getTypeOfPropertyOfType(getTypeFromTypeNode(context, jsDocTypeLiteral), name.escapedText);\r\n                const overrideTypeNode = typeViaParent && jsDocProperty.typeExpression && getTypeFromTypeNode(context, jsDocProperty.typeExpression.type) !== typeViaParent ? typeToTypeNodeHelper(typeViaParent, context) : undefined;\r\n                return overrideTypeNode;\r\n            },\r\n            enterNewScope(context, node) {\r\n                if (isFunctionLike(node) || isJSDocSignature(node)) {\r\n                    const signature = getSignatureFromDeclaration(node);\r\n                    return enterNewScope(context as NodeBuilderContext, node, signature.parameters, signature.typeParameters);\r\n                }\r\n                else {\r\n                    const typeParameters = isConditionalTypeNode(node) ? getInferTypeParameters(node) :\r\n                        [getDeclaredTypeOfTypeParameter(getSymbolOfDeclaration(node.typeParameter))];\r\n                    return enterNewScope(context as NodeBuilderContext, node, /*expandedParams*/ undefined, typeParameters);\r\n                }\r\n            },\r\n            markNodeReuse<T extends Node>(context: SyntacticTypeNodeBuilderContext, range: T, location: Node | undefined) {\r\n                return setTextRange(context as NodeBuilderContext, range, location);\r\n            },\r\n            trackExistingEntityName<T extends EntityNameOrEntityNameExpression>(context: SyntacticTypeNodeBuilderContext, node: T) {\r\n                return trackExistingEntityName(node, context as NodeBuilderContext);\r\n            },\r\n            trackComputedName(context: SyntacticTypeNodeBuilderContext, accessExpression: EntityNameOrEntityNameExpression) {\r\n                trackComputedName(accessExpression, context.enclosingDeclaration, context as NodeBuilderContext);\r\n            },\r\n            getModuleSpecifierOverride(syntacticContext, parent, lit) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                if (context.bundled || context.enclosingFile !== getSourceFileOfNode(lit)) {\r\n                    let name = lit.text;\r\n                    const originalName = name;\r\n                    const nodeSymbol = getNodeLinks(parent).resolvedSymbol;\r\n                    const meaning = parent.isTypeOf ? SymbolFlags.Value : SymbolFlags.Type;\r\n                    const parentSymbol = nodeSymbol\r\n                        && isSymbolAccessible(nodeSymbol, context.enclosingDeclaration, meaning, /*shouldComputeAliasesToMakeVisible*/ false).accessibility === SymbolAccessibility.Accessible\r\n                        && lookupSymbolChain(nodeSymbol, context, meaning, /*yieldModuleSymbol*/ true)[0];\r\n                    if (parentSymbol && isExternalModuleSymbol(parentSymbol)) {\r\n                        name = getSpecifierForModuleSymbol(parentSymbol, context);\r\n                    }\r\n                    else {\r\n                        const targetFile = getExternalModuleFileFromDeclaration(parent);\r\n                        if (targetFile) {\r\n                            name = getSpecifierForModuleSymbol(targetFile.symbol, context);\r\n                        }\r\n                    }\r\n                    if (name.includes(\"/node_modules/\")) {\r\n                        context.encounteredError = true;\r\n                        if (context.tracker.reportLikelyUnsafeImportRequiredError) {\r\n                            context.tracker.reportLikelyUnsafeImportRequiredError(name, nodeSymbol ? unescapeLeadingUnderscores(nodeSymbol.escapedName) : undefined);\r\n                        }\r\n                    }\r\n                    if (name !== originalName) {\r\n                        return name;\r\n                    }\r\n                }\r\n            },\r\n            canReuseTypeNode(context, typeNode) {\r\n                return canReuseTypeNode(context as NodeBuilderContext, typeNode);\r\n            },\r\n            canReuseTypeNodeAnnotation(syntacticContext: SyntacticTypeNodeBuilderContext, node: Declaration, existing: TypeNode, symbol: Symbol | undefined, requiresAddingUndefined?: boolean) {\r\n                const context = syntacticContext as NodeBuilderContext;\r\n                if (context.enclosingDeclaration === undefined) return false;\r\n\r\n                symbol ??= getSymbolOfDeclaration(node);\r\n                let type = context.enclosingSymbolTypes?.get(getSymbolId(symbol));\r\n                if (type === undefined) {\r\n                    if (symbol.flags & SymbolFlags.Accessor) {\r\n                        type = node.kind === SyntaxKind.SetAccessor ? getWriteTypeOfSymbol(symbol) : getTypeOfAccessors(symbol);\r\n                    }\r\n                    else if (isValueSignatureDeclaration(node)) {\r\n                        type = getReturnTypeOfSignature(getSignatureFromDeclaration(node));\r\n                    }\r\n                    else {\r\n                        type = getTypeOfSymbol(symbol);\r\n                    }\r\n                }\r\n                let annotationType = getTypeFromTypeNodeWithoutContext(existing);\r\n                if (isErrorType(annotationType)) {\r\n                    // allow \"reusing\" type nodes that resolve to error types\r\n                    // those can't truly be reused but it prevents cascading errors in isolatedDeclarations\r\n                    // for source with errors there is no guarantee to emit correct code anyway\r\n                    return true;\r\n                }\r\n                if (requiresAddingUndefined && annotationType) {\r\n                    annotationType = addOptionality(annotationType, !isParameter(node));\r\n                }\r\n                return !!annotationType && typeNodeIsEquivalentToType(node, type, annotationType) && existingTypeNodeIsNotReferenceOrIsReferenceWithCompatibleTypeArgumentCount(existing, type);\r\n            },\r\n        };",
    "offset": 82,
    "old": "e",
    "replacement": "k"
  },
  {
    "key": "createNodeBuilder return",
    "file": "src/compiler/checker.ts",
    "anchor": "return {\r\n            syntacticBuilderResolver,\r\n            typeToTypeNode: (type: Type, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker, maximumLength?: number, verbosityLevel?: number, out?: WriterContextOut) => withContext(enclosingDeclaration, flags, internalFlags, tracker, maximumLength, verbosityLevel, context => typeToTypeNodeHelper(type, context), out),\r\n            typePredicateToTypePredicateNode: (typePredicate: TypePredicate, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => typePredicateToTypePredicateNodeHelper(typePredicate, context)),\r\n            serializeTypeForDeclaration: (declaration: HasInferredType, symbol: Symbol, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => syntacticNodeBuilder.serializeTypeOfDeclaration(declaration, symbol, context)),\r\n            serializeReturnTypeForSignature: (signature: SignatureDeclaration, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => syntacticNodeBuilder.serializeReturnTypeForSignature(signature, getSymbolOfDeclaration(signature), context)),\r\n            serializeTypeForExpression: (expr: Expression, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => syntacticNodeBuilder.serializeTypeOfExpression(expr, context)),\r\n            indexInfoToIndexSignatureDeclaration: (indexInfo: IndexInfo, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => indexInfoToIndexSignatureDeclarationHelper(indexInfo, context, /*typeNode*/ undefined)),\r\n            signatureToSignatureDeclaration: (signature: Signature, kind: SignatureDeclaration[\"kind\"], enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker, maximumLength?: number, verbosityLevel?: number, out?: WriterContextOut) => withContext(enclosingDeclaration, flags, internalFlags, tracker, maximumLength, verbosityLevel, context => signatureToSignatureDeclarationHelper(signature, kind, context), out),\r\n            symbolToEntityName: (symbol: Symbol, meaning: SymbolFlags, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToName(symbol, context, meaning, /*expectsIdentifier*/ false)),\r\n            symbolToExpression: (symbol: Symbol, meaning: SymbolFlags, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToExpression(symbol, context, meaning)),\r\n            symbolToTypeParameterDeclarations: (symbol: Symbol, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => typeParametersToTypeParameterDeclarations(symbol, context)),\r\n            symbolToParameterDeclaration: (symbol: Symbol, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToParameterDeclaration(symbol, context)),\r\n            typeParameterToDeclaration: (parameter: TypeParameter, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker, maximumLength?: number, verbosityLevel?: number, out?: WriterContextOut) => withContext(enclosingDeclaration, flags, internalFlags, tracker, maximumLength, verbosityLevel, context => typeParameterToDeclaration(parameter, context), out),\r\n            symbolTableToDeclarationStatements: (symbolTable: SymbolTable, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolTableToDeclarationStatements(symbolTable, context)),\r\n            symbolToNode: (symbol: Symbol, meaning: SymbolFlags, enclosingDeclaration?: Node, flags?: NodeBuilderFlags, internalFlags?: InternalNodeBuilderFlags, tracker?: SymbolTracker) => withContext(enclosingDeclaration, flags, internalFlags, tracker, /*maximumLength*/ undefined, /*verbosityLevel*/ undefined, context => symbolToNode(symbol, context, meaning)),\r\n            symbolToDeclarations,\r\n        };",
    "offset": 61,
    "old": "t",
    "replacement": "k"
  },
  {
    "key": "nodeBuilder",
    "file": "src/compiler/checker.ts",
    "anchor": "var nodeBuilder = createNodeBuilder();",
    "offset": 18,
    "old": "c",
    "replacement": "k"
  },
  {
    "key": "syntacticNodeBuilder",
    "file": "src/compiler/checker.ts",
    "anchor": "var syntacticNodeBuilder = createSyntacticTypeNodeBuilder(compilerOptions, nodeBuilder.syntacticBuilderResolver);",
    "offset": 58,
    "old": "c",
    "replacement": "k"
  }
];
const compilerOptions = {target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext};
const hash = text => createHash('sha256').update(text).digest('hex');
const parse = (file, text) => ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
const count = (text, piece) => text.split(piece).length - 1;
function nodes(root, match) {
    const result = [];
    function visit(node) {
        if (match(node)) result.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return result;
}
function same(actual, expected, file) {
    assert.equal(Buffer.byteLength(actual), Buffer.byteLength(expected), file + ' byte length');
    if (actual !== expected) {
        const offset = [...actual.slice(0, expected.length)].findIndex((ch, i) => ch !== expected[i]);
        assert.equal(actual.slice(offset, offset + 80), expected.slice(offset, offset + 80),
            file + ' first differing span at ' + offset);
        assert.fail(file + ' differs');
    }
}
function once(text, anchor, replacement) {
    assert.equal(count(text, anchor), 1, 'unique fixture anchor');
    return text.replace(anchor, () => replacement);
}
async function snapshot(tree, side, selected = inputFiles) {
    const run = promisify(execFile);
    return Object.fromEntries(await Promise.all(selected.map(async file => [file, (await run('git',
        ['-C', tree, 'show', `${ref}-${side}:${file}`],
        {encoding:'utf8', maxBuffer:16 * 1024 * 1024})).stdout])));
}
function assertions(file, source) {
    return nodes(source, ts.isAsExpression).map(node => node.getText(source));
}
function methods(source) {
    const targets = nodes(source, node => ts.isVariableDeclaration(node) && node.name.getText() === 'syntacticBuilderResolver');
    assert.equal(targets.length, 1);
    return targets[0].initializer.properties.filter(ts.isMethodDeclaration)
        .flatMap(method => nodes(method, node => ts.isAsExpression(node) && node.type.getText() === 'NodeBuilderContext')
            .map((node, index) => method.name.getText() + (index ? ' ' + (index + 1) : '')));
}
function scope(source) {
    const found = source.statements.filter(node => ts.isInterfaceDeclaration(node) &&
        node.name.text === 'SyntacticTypeNodeBuilderContext');
    assert.equal(found.length, 1);
    return found[0].getText(source);
}
let failures = 0;
function row(name, body) {
    try {
        body();
        console.log('PASS ' + name);
    } catch (error) {
        failures++;
        console.log('FAIL ' + name + ' :: ' + error.message.replace(/\n/g, ' '));
        // The line verify's Mutants step reads as this row's own failure, which a mutant's row names in its Red cell.
        console.log('--- FAIL: TestTrackerGenericContext/' + name.replace(/[^A-Za-z0-9_.-]+/g, '_') + ' (' +
            error.message.split('\n')[0] + ')');
    }
}
function withInputTree(input, run) {
    const tree = fs.mkdtempSync(path.join(os.tmpdir(), 'tracker-generic-test-'));
    try {
        for (const file of Object.keys(input)) {
            const name = path.join(tree, file);
            fs.mkdirSync(path.dirname(name), {recursive: true});
            fs.writeFileSync(name, input[file]);
        }
        run(tree);
    } finally {
        fs.rmSync(tree, {recursive: true, force: true});
    }
}
function refuses(input, message, configure = () => ({})) {
    withInputTree(input, tree => {
        const {root = tree, check = () => {}} = configure(tree);
        try {
            const expected = typeof message === 'function' ? message(root) : message;
            const admitted = Array.isArray(expected) ? expected : [expected];
            assert.throws(() => adapt(root), error => {
                assert(admitted.includes(error.message), error.message);
                return true;
            });
        } finally {
            for (const file of Object.keys(input)) {
                same(fs.readFileSync(path.join(tree, file), 'utf8'), input[file], file);
            }
            check();
        }
    });
}
function message(key, file) {
    return `tracker generic context: ${key} text drift in ${file}`;
}

async function main() {
    assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
    assert.equal(ts.version, '6.0.3');
    const before = await snapshot(process.argv[2], 'before');
    const after = await snapshot(process.argv[2], 'after');
    const planned = plan(before);
    const beforeAst = Object.fromEntries(files.map(file => [file, parse(file, before[file])]));
    const afterAst = Object.fromEntries(files.map(file => [file, parse(file, planned[file])]));
    row('-before plans the -after snapshot', () => {
        for (const file of files) same(planned[file], after[file], file);
    });
    row('output is head G', () => {
        for (const file of files) {
            let expected = before[file];
            let added = 0;
            let removed = 0;
            for (const patch of hunks[file]) {
                const lines = patch.match(/[^\n]*\n/g);
                const old = lines.filter(line => line[0] !== '+').map(line => line.slice(1)).join('');
                const next = lines.filter(line => line[0] !== '-').map(line => line.slice(1)).join('');
                expected = once(expected, old, next);
                added += lines.filter(line => line[0] === '+').length;
                removed += lines.filter(line => line[0] === '-').length;
            }
            const target = file === expression ? 44 : 25;
            assert.deepEqual([added, removed], [target, target], file + ' line counts');
            same(planned[file], expected, file);
            console.log('SHA256 ' + hash(planned[file]) + ' ' + file);
        }
    });
    row('18 casts removed', () => {
        const expected = mutations.filter(entry => entry.key.startsWith('cast in ')).map(entry => entry.key.slice(8));
        assert.equal(expected.length, 18);
        assert.deepEqual(methods(beforeAst[checker]), expected);
        assert.deepEqual(methods(afterAst[checker]), []);
        for (const file of files) {
            const old = assertions(file, beforeAst[file]);
            const next = assertions(file, afterAst[file]);
            if (file === checker) {
                assert.equal(old.length - next.length, 18);
                const phrases = old.filter(text => !text.endsWith(' as NodeBuilderContext'));
                assert.deepEqual(next.filter(text => !text.endsWith(' as NodeBuilderContext')), phrases);
            } else {
                assert.deepEqual(next, old);
            }
        }
    });
    row('three type parameters', () => {
        const expected = ['C extends SyntacticTypeNodeBuilderContext'];
        for (const [file, name] of [[expression,'createSyntacticTypeNodeBuilder'],
            [types,'SyntacticTypeNodeBuilderResolver'],[types,'SyntacticNodeBuilder']]) {
            const candidates = afterAst[file].statements.filter(node => node.name?.text === name);
            assert.equal(candidates.length, 1, name);
            assert.deepEqual(candidates[0].typeParameters?.map(node => node.getText()), expected, name);
        }
        assert.equal(count(planned[checker], ': SyntacticTypeNodeBuilderResolver<NodeBuilderContext> ='), 1);
        assert.equal(count(planned[checker], 'createSyntacticTypeNodeBuilder<NodeBuilderContext>('), 1);
    });
    row('tracker stays readonly', () => {
        const text = scope(afterAst[types]);
        assert.equal(text, scope(beforeAst[types]));
        assert.equal(count(text, 'readonly tracker'), 1);
    });
    row('stock JavaScript identical', () => {
        for (const file of files) {
            const emit = text => ts.transpileModule(text, {fileName:file, compilerOptions}).outputText;
            same(emit(planned[file]), emit(before[file]), file);
        }
    });
    row('already adapted refuses', () => refuses(after, 'tracker generic context: already adapted in ' + expression));
    for (const {key,file,anchor,offset,old,replacement} of mutations) {
        row(key + ' drift refuses', () => {
            assert.equal(anchor.slice(offset, offset + old.length), old);
            const changed = anchor.slice(0, offset) + replacement + anchor.slice(offset + old.length);
            refuses({...before, [file]: once(before[file], anchor, changed)}, message(key, file));
        });
    }
    function appendStatement(statement) {
        const anchor = 'var syntacticNodeBuilder = createSyntacticTypeNodeBuilder(compilerOptions, nodeBuilder.syntacticBuilderResolver);';
        return {...before, [checker]: once(before[checker], anchor, anchor + '\r\n    ' + statement)};
    }
    const referenceDrift = message('builder references', checker);
    function changedChecker(text) {
        return {...before, [checker]: text};
    }
    function outsideAt(name, text, offset) {
        const prefix = text.slice(0, offset);
        const lines = prefix.split('\n');
        return `tracker generic context: ${name} occurs outside its pinned sites in ${checker}:${lines.length}:${lines.at(-1).length + 1}`;
    }
    function appendedOutside(name, input, occurrences) {
        const text = input[checker];
        const identifiers = nodes(parse(checker, text), node => ts.isIdentifier(node) && node.text === name);
        assert.equal(identifiers.length, occurrences + 1);
        return outsideAt(name, text, identifiers.at(-1).getStart());
    }
    const receiverDrift = 'tracker generic context: nodeBuilder used other than as a property receiver in ' + checker;
    row('builder reference added refuses', () => {
        const input = appendStatement('void syntacticNodeBuilder.tryReuseExistingTypeNode;');
        refuses(input, [referenceDrift, appendedOutside('syntacticNodeBuilder', input, 12)]);
    });
    const barrel = 'src/compiler/_namespaces/ts.ts';
    const bindingDrift = file => 'tracker generic context: ' + file + ' text drift';
    const creator = 'createSyntacticTypeNodeBuilder';
    row('relative barrel redirection refuses', () => {
        const wrapper = 'src/compiler/trackerCreatorWrapper.ts';
        const wrapperText = 'import { createSyntacticTypeNodeBuilder as create } from "./expressionToTypeNode.js";\r\n' +
            'export function createSyntacticTypeNodeBuilder(...args: Parameters<typeof create>) { return create(...args); }\r\n';
        const redirect = 'export { createSyntacticTypeNodeBuilder } from "../trackerCreatorWrapper.js";\r\n';
        const text = before[barrel] + redirect;
        refuses({...before, [barrel]: text, [wrapper]: wrapperText}, outsideSpan(creator, barrel, text, creator));
    });
    row('non-relative hop refuses', () => {
        const message = file => 'tracker generic context: non-relative specifier on the binding path in ' + file;
        refuses({...before, [barrel]: once(before[barrel], '"../expressionToTypeNode.js"', '"wrapper"')}, message(barrel));
        refuses({...before, [checker]: once(before[checker], '"./_namespaces/ts.js"', '"wrapper"')}, message(checker));
    });
    row('checker import block drift refuses', () => {
        refuses({...before, [checker]: once(before[checker], 'from "./_namespaces/ts.js";', 'from "./_namespaces/ts.js" ;')},
            bindingDrift(checker));
    });
    const compilerConfig = 'src/compiler/tsconfig.json';
    function configured(change) {
        const parsed = ts.parseConfigFileTextToJson(compilerConfig, before[compilerConfig]);
        assert.equal(parsed.error, undefined);
        change(parsed.config);
        return JSON.stringify(parsed.config);
    }
    function suffixed(config) {
        config.compilerOptions = {...config.compilerOptions, moduleSuffixes: ['.review', '']};
    }
    const suffixedCreator = 'src/compiler/expressionToTypeNode.review.ts';
    const rerouted = 'tracker generic context: ../expressionToTypeNode.js from ' + barrel +
        ' no longer resolves to ' + expression;
    row('module suffixes in the compiler config refuse', () => {
        refuses({...before, [compilerConfig]: configured(suffixed), [suffixedCreator]: 'export {};\n'}, rerouted);
    });
    row('module suffixes in an extended third config refuse', () => {
        const third = configured(config => config.extends = [config.extends, '../review-extra.json']);
        refuses({...before, [compilerConfig]: third, 'src/review-extra.json':
            '{"compilerOptions":{"moduleSuffixes":[".review",""]}}', [suffixedCreator]: 'export {};\n'}, rerouted);
    });
    row('config that does not parse or cannot be read refuses', () => {
        const prefix = 'tracker generic context: ' + compilerConfig + " can't be read: ";
        for (const text of ['{', configured(config => config.extends = '../review-missing.json')]) {
            withInputTree({...before, [compilerConfig]: text}, tree => {
                assert.throws(() => adapt(tree), error => error.message.startsWith(prefix));
                for (const file of files) same(fs.readFileSync(path.join(tree, file), 'utf8'), before[file], file);
            });
        }
    });
    row('alias export in another starred file refuses', () => {
        const wrapper = 'src/compiler/trackerCreatorWrapper.ts';
        const text = 'const wrapper = 0;\r\nexport { wrapper as ' + creator + ' };\r\n';
        const star = 'export * from "../trackerCreatorWrapper.js";\r\n';
        refuses({...before, [barrel]: before[barrel] + star, [wrapper]: text},
            outsideSpan(creator, wrapper, text, creator));
    });
    row('edited type name in the barrel refuses', () => {
        const name = 'SyntacticNodeBuilder';
        const text = before[barrel] + 'export type { ' + name + ' as ReviewBarrel } from "../types.js";\r\n';
        refuses({...before, [barrel]: text}, outsideSpan(name, barrel, text, name));
    });
    row('second creator star refuses', () => {
        const text = before[barrel] + 'export * from "../expressionToTypeNode.js";\r\n';
        refuses({...before, [barrel]: text},
            'tracker generic context: ' + barrel + ' needs exactly one export * from "../expressionToTypeNode.js"');
    });
    for (const [name, file, change] of [
        ['unrelated barrel line', barrel, () => before[barrel] + 'export const reviewUnrelated = 1;\r\n'],
        ['unrelated compiler option', compilerConfig,
            () => configured(config => config.compilerOptions = {...config.compilerOptions, removeComments: true})],
    ]) {
        row(name + ' passes', () => {
            const output = plan({...before, [file]: change()});
            for (const edited of files) same(output[edited], planned[edited], edited);
        });
    }
    row('changed package.json passes', () => {
        const text = '{"name":"review","version":"0.0.0"}\n';
        withInputTree({...before, 'package.json': text}, tree => {
            assert.deepEqual(adapt(tree), {files: 3});
            for (const file of files) same(fs.readFileSync(path.join(tree, file), 'utf8'), planned[file], file);
            same(fs.readFileSync(path.join(tree, 'package.json'), 'utf8'), text, 'package.json');
        });
    });
    for (const [name, statement, diagnostic] of [
        ['bracket read', 'void nodeBuilder["syntacticBuilderResolver"];', [receiverDrift, referenceDrift]],
        ['dot read', 'void nodeBuilder.syntacticBuilderResolver;', referenceDrift],
        ['alias', 'const b = nodeBuilder;', receiverDrift],
        ['destructuring', 'const { syntacticBuilderResolver } = nodeBuilder;', [receiverDrift, referenceDrift]],
        ['optional property read', 'nodeBuilder?.typeToTypeNode;', receiverDrift],
        ['literal key elsewhere', 'const key = "syntacticBuilderResolver";', referenceDrift],
        ['joined template', 'const key = `syntacticBuilderResolver`;', referenceDrift],
        ['template with substitution beside nodeBuilder', 'void [nodeBuilder.typeToTypeNode, `key${value}`];', receiverDrift],
    ]) {
        row(name + ' refuses', () => {
            const input = appendStatement(statement);
            const admitted = Array.isArray(diagnostic) ? [...diagnostic] : [diagnostic];
            if (statement.includes('nodeBuilder')) admitted.push(appendedOutside('nodeBuilder', input, 28));
            if (name === 'dot read' || name === 'destructuring') {
                admitted.push(appendedOutside('syntacticBuilderResolver', input, 3));
            }
            if (name === 'bracket read' || name === 'literal key elsewhere' || name === 'joined template') {
                const text = input[checker];
                const token = statement.includes('"') ? '"syntacticBuilderResolver"' : '`syntacticBuilderResolver`';
                admitted.push(outsideAt('syntacticBuilderResolver', text, text.indexOf(token)));
            }
            refuses(input, admitted);
        });
    }
    row('lexical shadow refuses', () => {
        const owner = 'export function createTypeChecker(host: TypeCheckerHost): TypeChecker {';
        const original = 'const reviewOriginalCreator = createSyntacticTypeNodeBuilder;';
        const initializer = '    var nodeBuilder = createNodeBuilder();';
        const wrapper = [
            '    function createSyntacticTypeNodeBuilder(...args: Parameters<typeof reviewOriginalCreator>) {',
            '        return reviewOriginalCreator(...args);',
            '    }',
        ].join('\r\n');
        const text = once(once(before[checker], owner, original + '\r\n\r\n' + owner),
            initializer, initializer + '\r\n' + wrapper);
        refuses(changedChecker(text), outsideAt('createSyntacticTypeNodeBuilder', text,
            text.indexOf(original) + original.indexOf('createSyntacticTypeNodeBuilder')));
    });
    for (const [name, owners] of [
        ['createSyntacticTypeNodeBuilder', []],
        ['createNodeBuilder', []],
        ['nodeBuilder', [receiverDrift]],
        ['syntacticBuilderResolver', [referenceDrift]],
        ['syntacticNodeBuilder', [referenceDrift,
            'tracker generic context: syntacticNodeBuilder used other than as a property receiver in ' + checker]],
        ['createTypeChecker', []],
    ]) {
        row(name + ' stray occurrence refuses', () => {
            const declaration = '{ const ' + name + ' = 0; }';
            const text = before[checker] + declaration + '\r\n';
            refuses(changedChecker(text), [...owners, outsideAt(name, text,
                before[checker].length + '{ const '.length)]);
        });
    }
    for (const name of ['NodeBuilderContext', 'SyntacticTypeNodeBuilderContext',
        'SyntacticTypeNodeBuilderResolver', 'SyntacticNodeBuilder']) {
        row(name + ' stray declaration refuses', () => {
            const declaration = 'interface ' + name + ' {}';
            const input = appendStatement(declaration);
            refuses(input, outsideAt(name, input[checker], input[checker].indexOf(declaration) + 'interface '.length));
        });
    }
    row('aliased import refuses', () => {
        // Keep the pinned top-level import block byte-for-byte.
        const declaration = 'import { SymbolTracker as NodeBuilderContext } from "./_namespaces/ts.js";';
        const text = before[checker] + 'declare module "./tracker-fixture.js" {\r\n    ' + declaration + '\r\n}\r\n';
        refuses(changedChecker(text), outsideAt('NodeBuilderContext', text,
            text.indexOf(declaration) + declaration.indexOf('NodeBuilderContext')));
    });
    for (const [name, statement] of [
        ['local type alias', 'type NodeBuilderContext = never;'],
        ['type parameter', 'function reviewContext<NodeBuilderContext>() {}'],
        ['creator name literal', 'void "createSyntacticTypeNodeBuilder";'],
    ]) {
        row(name + ' refuses', () => {
            const binding = name === 'creator name literal' ? 'createSyntacticTypeNodeBuilder' : 'NodeBuilderContext';
            const input = appendStatement(statement);
            const position = statement.indexOf(binding) - (name === 'creator name literal' ? 1 : 0);
            refuses(input, outsideAt(binding, input[checker], input[checker].indexOf(statement) + position));
        });
    }
    row('type use of an unedited type passes', () => {
        const statement = 'let reviewContext: NodeBuilderContext | undefined;';
        const input = appendStatement(statement);
        const output = plan(input);
        const anchor = 'var syntacticNodeBuilder = createSyntacticTypeNodeBuilder<NodeBuilderContext>(compilerOptions, nodeBuilder.syntacticBuilderResolver);';
        // The output comparison also works for edit-only wrong versions.
        const plannedAnchor = planned[checker].includes(anchor) ? anchor :
            'var syntacticNodeBuilder = createSyntacticTypeNodeBuilder(compilerOptions, nodeBuilder.syntacticBuilderResolver);';
        same(output[checker], once(planned[checker], plannedAnchor, plannedAnchor + '\r\n    ' + statement), checker);
        for (const file of files.filter(file => file !== checker)) same(output[file], planned[file], file);
    });
    function outsideSpan(name, file, text, spelling) {
        assert.equal(count(text, spelling), 1);
        const lines = text.slice(0, text.indexOf(spelling)).split('\n');
        return `tracker generic context: ${name} at ${file}:${lines.length}:${lines.at(-1).length + 1} is outside every pinned or edited span`;
    }
    for (const [rowName, name, statement] of [
        ['bare use of an edited type refuses', 'SyntacticTypeNodeBuilderResolver',
            'type ReviewResolver = SyntacticTypeNodeBuilderResolver;'],
        ['bare use of SyntacticNodeBuilder refuses', 'SyntacticNodeBuilder',
            'type ReviewBuilder = SyntacticNodeBuilder;'],
    ]) {
        row(rowName, () => {
            const input = appendStatement(statement);
            refuses(input, outsideSpan(name, checker, input[checker], name + ';'));
        });
    }
    row('bare use in another file refuses', () => {
        const file = 'src/compiler/reviewResolver.ts';
        const name = 'SyntacticTypeNodeBuilderResolver';
        const text = 'type ReviewResolver = import("./types.js").' + name + ';\r\n';
        refuses({...before, [file]: text}, outsideSpan(name, file, text, name));
    });
    row('derived set matches the edit list', () => {
        const located = locate(before);
        const expected = [];
        for (const file of files) {
            const next = parse(file, after[file]);
            for (const declaration of nodes(beforeAst[file], ts.isInterfaceDeclaration)) {
                const sameName = nodes(next, node => ts.isInterfaceDeclaration(node) &&
                    node.name.text === declaration.name.text);
                if (!sameName.some(node => node.getText() === declaration.getText())) {
                    expected.push(declaration.name.text);
                }
            }
        }
        const actual = [...editedTypeNames(located.sources, editsFor(located))].sort();
        assert.deepEqual(actual, [...new Set(expected)].sort());
        console.log('EDITED TYPE NAMES ' + actual.join(', '));
    });
    row('expressionToTypeNode import text drift refuses', () => {
        const text = once(before[expression], 'from "./_namespaces/ts.js";', 'from "./_namespaces/ts.js" ;');
        refuses({...before, [expression]: text}, message('expressionToTypeNode import', expression));
    });
    row('edited name outside every span refuses', () => {
        const file = 'src/compiler/reviewSpan.ts';
        const name = 'SyntacticTypeNodeBuilderResolver';
        const spelling = 'SyntacticTypeNodeBuilder\\u0052esolver';
        const text = 'type ReviewOutside = import("./types.js").' + spelling + ';\r\n';
        refuses({...before, [file]: text}, outsideSpan(name, file, text, spelling));
    });
    const resolverName = 'SyntacticTypeNodeBuilderResolver';
    const builderName = 'SyntacticNodeBuilder';
    const quotedImport = 'import type { "' + resolverName + '" as ReviewResolver } from "./types.js";';
    function refusesQuote(file, name, text) {
        refuses({...before, [file]: text}, outsideSpan(name, file, text, '"' + name + '"'));
    }
    row('quoted import name of an edited type refuses', () => {
        refusesQuote('src/compiler/reviewQuoted.ts', resolverName,
            quotedImport + '\nexport type ReviewQuoted = ReviewResolver;\n');
    });
    row('quoted export name of an edited type refuses', () => {
        const file = 'src/compiler/reviewQuotedExport.ts';
        refusesQuote(file, builderName, 'export type { "' + builderName + '" as ReviewExport } from "./types.js";\n');
        refusesQuote(file, builderName, 'export type { ReviewExport as "' + builderName + '" } from "./types.js";\n');
    });
    const utilities = 'src/compiler/utilities.ts';
    const utilitySource = (await snapshot(process.argv[2], 'before', [utilities]))[utilities];
    row('quoted name in a file other than checker.ts refuses', () => {
        refusesQuote(utilities, resolverName, quotedImport + '\r\n' + utilitySource);
    });
    row('quoted namespace export of an edited type refuses', () => {
        refusesQuote('src/compiler/reviewQuotedNamespace.ts', builderName,
            'export * as "' + builderName + '" from "./types.js";\n');
    });
    row('quoted name of an unedited type passes', () => {
        const file = 'src/compiler/reviewQuotedUnedited.ts';
        const text = quotedImport.replace(resolverName, 'NodeBuilderContext') + '\n';
        const output = plan({...before, [file]: text});
        for (const name of files) same(output[name], planned[name], name);
    });
    const entryMessage = file => `tracker generic context: ${file} is not a regular file or a directory`;
    function link(tree, file, target, kind) {
        const filename = path.join(tree, file);
        fs.symlinkSync(target, filename, kind);
        return () => {
            assert(fs.lstatSync(filename).isSymbolicLink(), file);
            assert.equal(fs.readlinkSync(filename), target, file);
        };
    }
    row('linked source file refuses', () => {
        const file = 'src/compiler/reviewLinked.ts';
        const target = 'review-linked.fixture';
        const text = 'export type ReviewLinked = import("./types.js").SyntacticTypeNodeBuilderResolver;\n';
        refuses({...before, [target]: text}, entryMessage(file), tree =>
            ({check: link(tree, file, '../../' + target, 'file')}));
    });
    row('linked source directory refuses', () => {
        const file = 'src/compiler/reviewLinkedDirectory';
        const target = 'review-linked-directory';
        refuses({...before, [target + '/payload.ts']: 'export {};\n'}, entryMessage(file), tree =>
            ({check: link(tree, file, '../../' + target, 'dir')}));
    });
    row('linked src root refuses', () => {
        refuses(before, entryMessage('src'), tree => {
            fs.renameSync(path.join(tree, 'src'), path.join(tree, 'review-src'));
            return {check: link(tree, 'src', 'review-src', 'dir')};
        });
        for (const suffix of ['', path.sep]) {
            refuses(before, root => entryMessage(path.resolve(root)), tree => {
                const root = path.join(tree, 'review-root') + suffix;
                return {root, check: link(tree, 'review-root', '.', 'dir')};
            });
        }
    });
    row('non-regular source entry refuses', () => {
        const file = 'src/compiler/review.fifo';
        refuses(before, entryMessage(file), tree => {
            const filename = path.join(tree, file);
            execFileSync('mkfifo', [filename]);
            return {check: () => assert(fs.lstatSync(filename).isFIFO(), file)};
        });
    });
    const bareModuleUse = 'export type R = import("./types.js").' + resolverName + ';\n';
    for (const [label, filename] of [
        ['module', 'reviewModule.mts'],
        ['commonjs', 'reviewCommon.cts'],
        ['jsx', 'reviewJsx.tsx'],
    ]) {
        row(label + '-extension file with a bare use refuses', () => {
            const file = 'src/compiler/' + filename;
            // The slashes are JSX text. A plain TS parse treats the use as a comment.
            const text = label === 'jsx'
                ? 'const view = <div>// {null as import("./types.js").' + resolverName + '}</div>;\n'
                : bareModuleUse;
            refuses({...before, [file]: text}, outsideSpan(resolverName, file, text, resolverName));
        });
    }
    row('module-extension file with an unedited name passes', () => {
        const file = 'src/compiler/reviewUnedited.mts';
        const text = 'import type { NodeBuilderContext } from "./checker.js";\n';
        withInputTree({...before, [file]: text}, tree => {
            adapt(tree);
            same(fs.readFileSync(path.join(tree, file), 'utf8'), text, file);
            for (const name of files) same(fs.readFileSync(path.join(tree, name), 'utf8'), planned[name], name);
        });
    });
    row('quoted name spelled with an escape refuses', () => {
        const file = 'src/compiler/reviewEscaped.ts';
        const spelling = '"\\u0053yntacticTypeNodeBuilderResolver"';
        const text = 'import type { ' + spelling + ' as ReviewEscaped } from "./types.js";\n';
        refuses({...before, [file]: text}, outsideSpan(resolverName, file, text, spelling));
    });
    row('adapt runs through to a write over a tree holding a hard link', () => {
        const target = 'src/compiler/reviewHardTarget.ts';
        const link = 'src/compiler/reviewHardLink.ts';
        const text = 'export {};\n';
        withInputTree({...before, [target]: text}, tree => {
            fs.linkSync(path.join(tree, target), path.join(tree, link));
            assert.deepEqual(adapt(tree), {files: 3});
            for (const file of inputFiles) {
                same(fs.readFileSync(path.join(tree, file), 'utf8'), after[file], file);
            }
            for (const file of [target, link]) {
                same(fs.readFileSync(path.join(tree, file), 'utf8'), text, file);
                assert.equal(fs.statSync(path.join(tree, file)).nlink, 2, file);
            }
            assert.equal(fs.statSync(path.join(tree, target)).ino, fs.statSync(path.join(tree, link)).ino);
        });
    });
    const propertySite = 'const typeNode = nodeBuilder.typeToTypeNode(';
    function rewriteReceiver(expression) {
        return once(before[checker], propertySite, 'const typeNode = ' + expression + '(');
    }
    row('optional call on a plain property passes', () => {
        const optional = 'const typeNode = nodeBuilder.typeToTypeNode?.(';
        const output = plan(changedChecker(rewriteReceiver('nodeBuilder.typeToTypeNode?.')));
        same(output[checker], once(planned[checker], propertySite, optional), checker);
        for (const file of files.filter(file => file !== checker)) same(output[file], planned[file], file);
    });
    for (const [name, replacement] of [
        ['bracket read', 'nodeBuilder["typeToTypeNode"]'],
        ['optional', 'nodeBuilder?.typeToTypeNode'],
    ]) {
        row('existing receiver made ' + (name === 'optional' ? name : 'a ' + name) + ' refuses', () => {
            refuses(changedChecker(rewriteReceiver(replacement)), receiverDrift);
        });
    }
    row('reference statement text changed refuses', () => {
        const original = 'result = syntacticNodeBuilder.serializeTypeOfAccessor(decl, symbol, context);';
        refuses(changedChecker(once(before[checker], original,
            original.replace('decl, symbol', 'symbol, decl'))), referenceDrift);
    });
    row('resolver method callee changed refuses', () => {
        const original = 'const symbol = getSymbolAtLocation(node, /*ignoreErrors*/ true);';
        refuses(changedChecker(once(before[checker], original,
            original.replace('getSymbolAtLocation', 'reviewGetSymbolAtLocation'))),
            message('syntacticBuilderResolver', checker));
    });
    row('parse failure is named', () => {
        refuses({...before, [expression]: before[expression] + '??'}, 'tracker generic context: ' + expression + ' does not parse');
    });
    for (const file of files) {
        const expected = 'tracker generic context: mixed or bare CR line endings in ' + file;
        row('LF among CRLF refuses ' + file, () => refuses({...before, [file]: '\n' + before[file]}, expected));
        row('bare CR refuses ' + file, () => refuses({...before, [file]: '\r' + before[file]}, expected));
    }
    process.exitCode = failures ? 1 : 0;
}
main().catch(error => { console.error(error.message); process.exitCode = 1; });
