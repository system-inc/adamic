//go:build darwin

package oracle

import "testing"

func TestMovesAgreesWithNode_malloc(test *testing.T) {
	test.Parallel()

	moveNativeVariant(test, "malloc")
}

func TestProduct_MovesNative_malloc(test *testing.T) {
	test.Parallel()
	moveBinary(test, "malloc")
}
