package lower

import (
	"fmt"
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// signatures writes the key's part for each call signature, then each construct signature, as countTypeShape lists
// it (#mh5kdde).
func (key *countTypeKey) signatures(typeChecker *checker.Checker, proven *checker.Type) {
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		key.mark('s')
		for _, signature := range typeChecker.GetSignaturesOfType(proven, kind) {
			// A synthesized signature has no declaration, which strictVariance reads as strict, as it does a
			// function's; its own mark keeps it apart from every declared kind anyway (#mh5kdde).
			if declaration := signature.Declaration(); declaration != nil {
				key.number(int64(declaration.Kind))
				key.number(int64(declaration.ModifierFlags() & ast.ModifierFlagsNonPublicAccessibilityModifier))
			} else {
				key.mark('-')
			}
			key.number(int64(signature.Flags()))
			if this := signature.ThisParameter(); this != nil {
				key.mark('t')
				key.typeId(typeChecker.GetTypeOfSymbol(this))
			} else {
				key.mark('-')
			}
			key.number(int64(len(signature.Parameters())))
			key.number(int64(signature.MinArgumentCount()))
			key.boolean(signature.HasRestParameter())
			for _, parameter := range signature.Parameters() {
				key.typeId(typeChecker.GetTypeOfSymbol(parameter))
			}
			key.typeId(typeChecker.GetReturnTypeOfSignature(signature))
			if predicate := typeChecker.GetTypePredicateOfSignature(signature); predicate != nil {
				key.mark('p')
				key.number(int64(predicate.Kind()))
				key.number(int64(predicate.ParameterIndex()))
				if predicate.Type() != nil {
					key.typeId(predicate.Type())
				} else {
					key.mark('-')
				}
			}
			key.mark('<')
			for _, parameter := range signature.TypeParameters() {
				key.typeId(parameter)
			}
			key.signatureAddress(signature.Target())
			key.mark(';')
		}
	}
}

// countTypeKey is countTypeShape's key as it's written, and whether a part of it couldn't be read, which makes the type
// a class of its own (#mh5kdde).
type countTypeKey struct {
	shape      []byte
	unreadable bool
}

func (key *countTypeKey) number(value int64) {
	key.shape = strconv.AppendInt(key.shape, value, 10)
	key.shape = append(key.shape, ',')
}

func (key *countTypeKey) boolean(value bool) {
	key.shape = strconv.AppendBool(key.shape, value)
	key.shape = append(key.shape, ',')
}

func (key *countTypeKey) text(value string) {
	key.shape = strconv.AppendQuote(key.shape, value)
	key.shape = append(key.shape, ',')
}

func (key *countTypeKey) mark(value byte) {
	key.shape = append(key.shape, value)
}

// symbolAddress names a symbol, which has no checker id the key can read, by its address, which the classing
// outlives none of (#mh5kdde).
func (key *countTypeKey) symbolAddress(value *ast.Symbol) {
	key.shape = fmt.Appendf(key.shape, "%p,", value)
}

// signatureAddress names a signature by its address, as symbolAddress names a symbol (#mh5kdde).
func (key *countTypeKey) signatureAddress(value *checker.Signature) {
	key.shape = fmt.Appendf(key.shape, "%p,", value)
}

// typeId names a nested type by its checker id. A type the checker didn't give is a part the key can't read
// (#mh5kdde).
func (key *countTypeKey) typeId(proven *checker.Type) {
	if proven == nil {
		key.unreadable = true
		return
	}
	key.shape = strconv.AppendUint(key.shape, uint64(proven.Id()), 10)
	key.shape = append(key.shape, ',')
}
