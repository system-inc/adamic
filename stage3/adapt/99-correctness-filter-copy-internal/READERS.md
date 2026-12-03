# Internal filter result readers

The stock checker resolved overload 3 at both adapted calls. A symbol walk
through the adapted source program, including harness and testRunner, found
seven references including three calls for the static owner and nine references
including five calls for the initialized owner. A tracked-checkout name
inventory adds generated copies, with no additional source calls. Locations
below are under adapted `src/compiler/transformers`.

| Call and caller                                                               | Array reads                                                                                                                          | Retention beside the source                                                                                                                                                                                                     |
| ----------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `classFields.ts:1473:57`, `isAnonymousClassNeedingAssignedName`               | `some` iterates twice at most, using element predicates.                                                                             | Local result spans an emit-flags check on the source class at :1479 before the second `some`.                                                                                                                                   |
| `classFields.ts:1914:38`, `visitClassDeclarationInNewClassLexicalEnvironment` | Length via `some`; iteration in `addPropertyOrClassStaticBlockStatements` at :2436.                                                  | Passes the result beside the name derived from the source class at :1916. Neither array is stored.                                                                                                                              |
| `classFields.ts:1965:53`, `visitClassExpressionInNewClassLexicalEnvironment`  | `some` at :2017 and :2032; iteration by the statement helper at :2436 or the expression helper at :2496.                             | Holds the result across `transformClassMembers(node)` at :1999 and `factory.updateClassExpression(node, ...)` at :2000. Later consumes the result while still consulting the original class, including its `emitNode` at :2033. |
| `ts.ts:1634:31`, `visitVariableStatement`                                     | Length and `map` at :1635 and :1643.                                                                                                 | Uses the parent statement as a text-range source at :1646. The result is local and is consumed before the range operation.                                                                                                      |
| `es2017.ts:595:27`, `visitVariableDeclarationListWithCollidingNames`          | Length at :596 and `map` at :603.                                                                                                    | With the result bound, the empty-result branch reads the original `node.declarations[0]!.name` at :598. The branch returns immediately after that read.                                                                         |
| `generators.ts:740:31`, `visitVariableStatement`                              | Length and `map` at :741 and :748.                                                                                                   | Uses the parent statement as the source-map range at :751, after consuming the result.                                                                                                                                          |
| `generators.ts:1362:27`, `transformAndEmitVariableDeclarationList`            | Takes the result length once and indexes repeatedly at :1363 to :1373. Keeps the array across transformations and emission at :1377. | Reads the original declarations to hoist names before filtering at :1356. The original list stays in the frame, with no further direct read after filtering.                                                                    |
| `generators.ts:1594:31`, `visitForStatement`                                  | Length and `map` at :1597 to :1598.                                                                                                  | Consumes the result while constructing a replacement for the original loop, passed at :1596. The input declaration list is its initializer.                                                                                     |

The `some` and `map` helpers in `core.ts:633` and `:321` read length and indexed elements. `map` pushes only into its own result. The class-field helpers iterate the static list, and their writes are to separate output arrays or emitted nodes. No traced path reads `pos`, `end`, `hasTrailingComma`, or `transformFlags` on the returned array. The ranges in the variable transformations are from AST nodes. No path compares or keys by the result array, including through `indexOf`. No path writes an element or metadata on it. The existing filtered result already lacks NodeArray metadata on any input with a rejected element.

## Retention windows

In `classFields.ts:1965` the result is held through the class update, then
consumed at :2017, :2032 to 2033 or :2060. The member traversal at :2104 and :2123
reads `node.members`. The `visitNodes` call at :2141 reads elements through
`visitorPublic.ts:354 to 356`; after a change, :360 slices the prefix and
:371/:376 push into that new array. When no element changes, :388 to 393 and :280
return the original array. The metadata setters at :262 to 263 target the changed
array. In the synthetic-member branch `classFields.ts:2183 to 2194` builds a
separate array and sets its range from `node.members`. The later consumers at
:2435 to 2447 and :2494 to 2511 write only output arrays and emitted nodes.

The class factory at `factory/nodeFactory.ts:3575 to 3581` compares the visited
members to the source members, with no filtered result involved. It returns
the original class or constructs a new class. At :3553 the new class receives
the visited member array via `createNodeArray`. This can reuse an existing
NodeArray. Its :1066 to 1067 fallback writes `transformFlags` at :7396 only if
the field is missing. Parsed arrays go through `parser.ts:2570 to 2573` and
`createNodeArray` initializes the field at :1093 to 1094; changed arrays use the
same factory. Adapted `debug.ts:567 to 583` is empty. The window has no element,
length, or metadata write on the original member array for those inputs.

In `es2017.ts:592 to 604`, hoisting reads original declarations before filtering
(:593, :607). The empty branch subsequently reads
`node.declarations[0]!.name` at :598 and passes just the name to the converter.
`factory/nodeConverters.ts:145 to 178` builds assignment patterns from mapped
binding elements or hands back the expression. `visitorPublic.ts:148 to 183`
visits that node and never receives either declaration array. The other
branch uses `core.ts:321 to 330` to map into a fresh expression array. Neither
branch writes to either original or filtered array.

The early freeze commit `8af0618f0b86e4586b72a851ad0f61bd10bdfa22` recorded one
metadata write attempt through another filter in the ES6 class code fix, plus
its rethrow. The completed archive `b43f88d7647a3da572951b4a5a990125f1f38648`
records zero writes at the internal sites: 11,433 static calls with 1,771
frozen source arrays and 2,893 initialized calls with 2,225 frozen source
arrays. Those arrays were frozen immediately on all-pass return, so a later
write during either window would be trapped if that caller took the path.
The counters are grouped by filter site. They do not prove that either
particular caller, or its all-pass retention branch, ran.

## Upstream source excerpts

These excerpts are from TypeScript 6.0.3 at `050880ce59e30b356b686bd3144efe24f875ebc8`.

The class expression holds the filtered result and transforms the original class before it consumes the result.

`src/compiler/transformers/classFields.ts:1965` to `:1967`

```ts
const staticPropertiesOrClassStaticBlocks = getStaticPropertiesAndClassStaticBlock(node);
const isClassWithConstructorReference = resolver.hasNodeCheckFlag(node, NodeCheckFlags.ContainsConstructorReference);
const requiresBlockScopedVar = resolver.hasNodeCheckFlag(node, NodeCheckFlags.BlockScopedBindingInLoop);
```

`src/compiler/transformers/classFields.ts:1997` to `:2007`

```ts
const modifiers = visitNodes(node.modifiers, modifierVisitor, isModifier);
const heritageClauses = visitNodes(node.heritageClauses, heritageClauseVisitor, isHeritageClause);
const { members, prologue } = transformClassMembers(node);
const classExpression = factory.updateClassExpression(
    node,
    modifiers,
    node.name,
    /*typeParameters*/ undefined,
    heritageClauses,
    members,
);
```

`src/compiler/transformers/classFields.ts:2016` to `:2020`

```ts
const hasTransformableStatics =
    (shouldTransformPrivateElementsOrClassStaticBlocks ||
        getInternalEmitFlags(node) & InternalEmitFlags.TransformPrivateStaticElements) &&
    some(
        staticPropertiesOrClassStaticBlocks,
        (node) =>
            isClassStaticBlockDeclaration(node) ||
            isPrivateIdentifierClassElementDeclaration(node) ||
            (shouldTransformInitializers && isInitializedProperty(node)),
    );
```

The member transform visits the original array and assembles synthetic members into a new list, taking only the source range from the old one.

`src/compiler/transformers/classFields.ts:2140` to `:2146`

```ts
let members = visitNodes(node.members, classElementVisitor, isClassElement);

// Create a synthetic constructor if necessary
let syntheticConstructor: ConstructorDeclaration | undefined;
if(!some(members, isConstructorDeclaration)) {
    syntheticConstructor = transformConstructor(/*constructor*/ undefined, node);
}
```

`src/compiler/transformers/classFields.ts:2181` to `:2194`

```ts
if(syntheticConstructor || syntheticStaticBlock) {
    let membersArray: ClassElement[] | undefined;
    const classThisAssignmentBlock = find(members, isClassThisAssignmentBlock);
    const classNamedEvaluationHelperBlock = find(members, isClassNamedEvaluationHelperBlock);
    membersArray = append(membersArray, classThisAssignmentBlock);
    membersArray = append(membersArray, classNamedEvaluationHelperBlock);
    membersArray = append(membersArray, syntheticConstructor);
    membersArray = append(membersArray, syntheticStaticBlock);
    const remainingMembers =
        classThisAssignmentBlock || classNamedEvaluationHelperBlock
            ? filter(
                  members,
                  (member) => member !== classThisAssignmentBlock && member !== classNamedEvaluationHelperBlock,
              )
            : members;
    membersArray = addRange(membersArray, remainingMembers);
    members = setTextRange(factory.createNodeArray(membersArray), /*location*/ node.members);
}
```

The visitor writes into a slice on change, sets metadata on the replacement and returns the original on no change.

`src/compiler/visitorPublic.ts:346` to `:364`

```ts
        const visited = node !== undefined ? (visitor ? visitor(node) : node) : undefined;
        if (updated !== undefined || visited === undefined || visited !== node) {
            if (updated === undefined) {
                // Ensure we have a copy of `nodes`, up to the current index.
                updated = nodes.slice(0, i);
                Debug.assertEachNode(updated, test);
            }
            if (visited) {
                if (isArray(visited)) {
                    for (const visitedNode of visited) {
                        Debug.assertNode(visitedNode, test);
                        updated.push(visitedNode);
                    }
                }
                else {
                    Debug.assertNode(visited, test);
                    updated.push(visited);
                }
            }
```

`src/compiler/visitorPublic.ts:259` to `:270`

```ts
const updated = visitArrayWorker(nodes, visitor, test, start, count);
if(updated !== (nodes as readonly Node[])) {
    // TODO(rbuckton): Remove dependency on `ts.factory` in favor of a provided factory.
    const updatedArray = factory.createNodeArray(updated, hasTrailingComma);
    setTextRangePosEnd(updatedArray, pos, end);
    return updatedArray;
}

// If we are here, updated === nodes. This means that it's still a NodeArray,
// and also that its contents passed the tests in visitArrayWorker, so has contents
// of type TOut.
return nodes;
```

The factory compares the visited list and reuses the old class or constructs a new class.

`src/compiler/factory/nodeFactory.ts:3685` to `:3692`

```ts
        return node.modifiers !== modifiers
                || node.name !== name
                || node.typeParameters !== typeParameters
                || node.heritageClauses !== heritageClauses
                || node.members !== members
            ? update(createClassExpression(modifiers, name, typeParameters, heritageClauses, members), node)
            : node;
    }
```

`src/compiler/factory/nodeFactory.ts:3659` to `:3663`

```ts
node.modifiers = asNodeArray(modifiers);
node.name = asName(name);
node.typeParameters = asNodeArray(typeParameters);
node.heritageClauses = asNodeArray(heritageClauses);
node.members = createNodeArray(members);
```

`src/compiler/factory/nodeFactory.ts:1173` to `:1180`

```ts
        else if (isNodeArray(elements)) {
            if (hasTrailingComma === undefined || elements.hasTrailingComma === hasTrailingComma) {
                // Ensure the transform flags have been aggregated for this NodeArray
                if (elements.transformFlags === undefined) {
                    aggregateChildrenFlags(elements as MutableNodeArray<T>);
                }
                Debug.attachNodeArrayDebugInfo(elements);
                return elements;
```

The retained static result is read by the emission loops. They append to output lists.

`src/compiler/transformers/classFields.ts:2434` to `:2445`

```ts
    function addPropertyOrClassStaticBlockStatements(statements: Statement[], properties: readonly (PropertyDeclaration | ClassStaticBlockDeclaration)[], receiver: LeftHandSideExpression) {
        for (const property of properties) {
            if (isStatic(property) && !shouldTransformPrivateElementsOrClassStaticBlocks) {
                continue;
            }

            const statement = transformPropertyOrClassStaticBlock(property, receiver);
            if (!statement) {
                continue;
            }

            statements.push(statement);
```

`src/compiler/transformers/classFields.ts:2493` to `:2508`

```ts
    function generateInitializedPropertyExpressionsOrClassStaticBlock(propertiesOrClassStaticBlocks: readonly (PropertyDeclaration | ClassStaticBlockDeclaration)[], receiver: LeftHandSideExpression) {
        const expressions: Expression[] = [];
        for (const property of propertiesOrClassStaticBlocks) {
            const expression = isClassStaticBlockDeclaration(property) ?
                setCurrentClassElementAnd(property, transformClassStaticBlockDeclaration, property) :
                setCurrentClassElementAnd(property, () => transformProperty(property, receiver), /*arg*/ undefined);
            if (!expression) {
                continue;
            }
            startOnNewLine(expression);
            setOriginalNode(expression, property);
            addEmitFlags(expression, getEmitFlags(property) & EmitFlags.NoComments);
            setSourceMapRange(expression, moveRangePastModifiers(property));
            setCommentRange(expression, property);
            expressions.push(expression);
        }
```

The ES2017 empty path forwards only the first declaration name. The other path maps into a separate expression array.

`src/compiler/transformers/es2017.ts:593` to `:605`

```ts
function visitVariableDeclarationListWithCollidingNames(node: VariableDeclarationList, hasReceiver: boolean) {
    hoistVariableDeclarationList(node);

    const variables = getInitializedVariables(node);
    if(variables.length === 0) {
        if(hasReceiver) {
            return visitNode(
                factory.converters.convertToAssignmentElementTarget(node.declarations[0].name),
                visitor,
                isExpression,
            );
        }
        return undefined;
    }

    return factory.inlineExpressions(map(variables, transformInitializedVariable));
}
```

`src/compiler/factory/nodeConverters.ts:173` to `:178`

```ts
    function convertToAssignmentElementTarget(node: BindingOrAssignmentElementTarget): Expression {
        if (isBindingPattern(node)) {
            return convertToAssignmentPattern(node);
        }

        return cast(node, isExpression);
```

`src/compiler/core.ts:319` to `:328`

```ts
/** @internal */
export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {
    let result: U[] | undefined;
    if (array !== undefined) {
        result = [];
        for (let i = 0; i < array.length; i++) {
            result.push(f(array[i], i));
        }
    }
    return result;
```
