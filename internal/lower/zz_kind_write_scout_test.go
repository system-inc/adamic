package lower

import (
	"fmt"
	"testing"
)

func TestKindWriteScout(t *testing.T) {
	defer func() {
		kindWriteScoutPass = ""
		kindWriteScoutTrace = nil
	}()
	for _, site := range []struct {
		name, field, source string
	}{
		// Keep the caller and Mutable even when the .ts readonly relation stops first.
		{"binder.bindContainer", "endFlowNode", `enum SyntaxKind { FunctionDeclaration, ArrowFunction, ClassStaticBlockDeclaration, CallSignature, MethodSignature, SourceFile }
interface Node { readonly kind: SyntaxKind }
interface Layout extends Node { id: number }
interface FlowNode { readonly flags: number }
interface FunctionDeclaration extends Layout { readonly kind: SyntaxKind.FunctionDeclaration; endFlowNode?: FlowNode }
interface ArrowFunction extends Layout { readonly kind: SyntaxKind.ArrowFunction; endFlowNode?: FlowNode }
interface ClassStaticBlockDeclaration extends Layout { readonly kind: SyntaxKind.ClassStaticBlockDeclaration; endFlowNode?: FlowNode }
interface CallSignatureDeclaration extends Layout { readonly kind: SyntaxKind.CallSignature }
interface MethodSignature extends Layout { readonly kind: SyntaxKind.MethodSignature }
interface SourceFile extends Layout { readonly kind: SyntaxKind.SourceFile; endFlowNode?: FlowNode }
type FunctionLikeDeclaration = FunctionDeclaration | ArrowFunction;
type IsControlFlowContainer = FunctionLikeDeclaration | ClassStaticBlockDeclaration | CallSignatureDeclaration | MethodSignature;
type IsContainer = FunctionDeclaration | SourceFile;
type HasContainerFlags = IsContainer | IsControlFlowContainer;
type Mutable<T extends object> = { -readonly [K in keyof T]: T[K]; };
const currentFlow: FlowNode = { flags: 1 };
function bind(node: Node, containerFlags: number): void {
    if (containerFlags) bindContainer(node as HasContainerFlags, containerFlags);
}
function bindContainer(node: Mutable<HasContainerFlags>, containerFlags: number): void {
    if (containerFlags & 1) {
        (node as FunctionLikeDeclaration | ClassStaticBlockDeclaration).endFlowNode = currentFlow;
    }
}
const fn: FunctionDeclaration = { id: 1, kind: SyntaxKind.FunctionDeclaration, endFlowNode: currentFlow };
bind(fn, 1);
`},
		{"binder.bindFunctionExpression", "flowNode", `enum SyntaxKind { FunctionExpression, ArrowFunction, AsExpression, CallSignature, Constructor }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Layout extends Node { readonly id: number }
interface FlowNode { readonly flags: number }
interface FlowContainer extends Layout { flowNode?: FlowNode }
interface FunctionExpression extends FlowContainer { readonly kind: SyntaxKind.FunctionExpression }
interface ArrowFunction extends FlowContainer { readonly kind: SyntaxKind.ArrowFunction }
interface AsExpression extends Layout { readonly kind: SyntaxKind.AsExpression }
interface CallSignatureDeclaration extends Layout { readonly kind: SyntaxKind.CallSignature }
interface ConstructorDeclaration extends Layout { readonly kind: SyntaxKind.Constructor }
const currentFlow: FlowNode = { flags: 1 };
function wider(node: Node): SyntaxKind {
    const view = node as AsExpression | CallSignatureDeclaration | ConstructorDeclaration | FunctionExpression | ArrowFunction;
    return view.kind;
}
function bindWorker(node: Node): void {
    switch (node.kind) {
        case SyntaxKind.FunctionExpression:
        case SyntaxKind.ArrowFunction:
            return bindFunctionExpression(node as FunctionExpression | ArrowFunction);
    }
}
function bindFunctionExpression(node: FunctionExpression | ArrowFunction): void {
    if (currentFlow) node.flowNode = currentFlow;
}
const fn: FunctionExpression = { pos: 0, id: 1, kind: SyntaxKind.FunctionExpression, flowNode: currentFlow };
wider(fn);
bindWorker(fn);
`},
		{"checker.isPropertyInitializedInConstructor", "flowNode", `enum SyntaxKind { PropertyAccessExpression, ElementAccessExpression, AsExpression, ArrayLiteralExpression, Identifier, PrivateIdentifier, ComputedPropertyName, ThisKeyword, Constructor }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Layout extends Node { readonly id: number }
interface FlowNode { readonly flags: number }
interface FlowContainer extends Layout { flowNode?: FlowNode | undefined }
interface PropertyAccessExpression extends FlowContainer { readonly kind: SyntaxKind.PropertyAccessExpression; readonly expression: Node }
interface ElementAccessExpression extends FlowContainer { readonly kind: SyntaxKind.ElementAccessExpression; readonly expression: Node }
interface AsExpression extends Layout { readonly kind: SyntaxKind.AsExpression }
interface ArrayLiteralExpression extends Layout { readonly kind: SyntaxKind.ArrayLiteralExpression }
interface Identifier extends Layout { readonly kind: SyntaxKind.Identifier }
interface PrivateIdentifier extends Layout { readonly kind: SyntaxKind.PrivateIdentifier }
interface ComputedPropertyName extends Layout { readonly kind: SyntaxKind.ComputedPropertyName; readonly expression: Node }
interface ConstructorDeclaration extends Layout { readonly kind: SyntaxKind.Constructor; returnFlowNode?: FlowNode }
const initialFlow: FlowNode = { flags: 1 };
function wider(node: Node): SyntaxKind {
    const view = node as AsExpression | ArrayLiteralExpression | PropertyAccessExpression | ElementAccessExpression;
    return view.kind;
}
function createThis(): Node {
    return { pos: 0, kind: SyntaxKind.ThisKeyword };
}
function createElementAccessExpression(expression: Node, index: number | Node): ElementAccessExpression {
    return { pos: 0, id: 1, kind: SyntaxKind.ElementAccessExpression, expression, flowNode: undefined };
}
function createPropertyAccessExpression(expression: Node, name: string | Identifier | PrivateIdentifier): PropertyAccessExpression {
    return { pos: 0, id: 1, kind: SyntaxKind.PropertyAccessExpression, expression, flowNode: undefined };
}
const factory = { createThis, createElementAccessExpression, createPropertyAccessExpression };
function isComputedPropertyName(node: Node): node is ComputedPropertyName {
    return node.kind === SyntaxKind.ComputedPropertyName;
}
function isPropertyInitializedInConstructor(propName: Identifier | PrivateIdentifier | ComputedPropertyName, constructor: ConstructorDeclaration): boolean {
    const reference = isComputedPropertyName(propName)
        ? factory.createElementAccessExpression(factory.createThis(), propName.expression)
        : factory.createPropertyAccessExpression(factory.createThis(), propName);
    reference.flowNode = constructor.returnFlowNode;
    return reference.flowNode !== undefined;
}
const nameNode: Identifier = { pos: 0, id: 1, kind: SyntaxKind.Identifier };
const ctor: ConstructorDeclaration = { pos: 0, id: 1, kind: SyntaxKind.Constructor, returnFlowNode: initialFlow };
const array: ArrayLiteralExpression = { pos: 0, id: 1, kind: SyntaxKind.ArrayLiteralExpression };
wider(array);
isPropertyInitializedInConstructor(nameNode, ctor);
`},
	} {
		var fallback string
		kindWriteScoutTrace = func(reason string) {
			fallback = reason
		}
		_, err := lowerSourceAs(t, site.source, ".ts")
		if err == nil {
			fmt.Printf("SCOUT %s today: lowers\n", site.name)
		} else {
			fmt.Printf("SCOUT %s today: %v\n", site.name, err)
		}
		kindWriteScoutTrace = nil
		kindWriteScoutPass = site.field
		_, err = lowerSourceAs(t, site.source, ".ts")
		kindWriteScoutPass = ""
		if err == nil {
			fmt.Printf("SCOUT %s behind: lowers\n", site.name)
		} else {
			fmt.Printf("SCOUT %s behind: %v\n", site.name, err)
		}
		if fallback == "" {
			fallback = "kindUnionWriteLiterals did not reach a fallback"
		}
		fmt.Printf("SCOUT %s fallback: %s\n", site.name, fallback)
	}
}
