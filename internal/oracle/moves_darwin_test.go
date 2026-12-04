//go:build darwin

package oracle

import "testing"

func TestMovesAgreesWithNodeMalloc(test *testing.T) {
	test.Parallel()

	moveNativeVariant(test, "malloc")
}

func TestProduct_MovesNativeMalloc(test *testing.T) {
	test.Parallel()
	moveBinary(test, "malloc")
}
