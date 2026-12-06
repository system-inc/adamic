package type_aware

import (
	"testing"
	"time"
)

func TestProduct_VolumeAgreementOracle(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "oracle")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementArchiveChecker(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "archive-checker")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementArchiveCheckerAsan(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "archive-checker-asan")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementVolume(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "volume")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementVolumeAsan(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "volume-asan")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementAssignableTypes(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "assignable-types")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementAssignableTypesNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "assignable-types-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementWidenedShape(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "widened-shape")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementWidenedShapeNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "widened-shape-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementEnumTypes(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "enum-types")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementEnumTypesNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "enum-types-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementScopeLocals(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "scope-locals")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementScopeLocalsNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "scope-locals-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementCallReturns(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "call-returns")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementCallReturnsNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "call-returns-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementPropertyShape(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "property-shape")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementPropertyShapeNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "property-shape-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementContextualShape(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "contextual-shape")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementContextualShapeNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "contextual-shape-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementSymbolOrigin(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "symbol-origin")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementSymbolOriginNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "symbol-origin-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementTypeOrigin(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "type-origin")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementTypeOriginNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "type-origin-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementPropertyInfo(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "property-info")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementPropertyInfoNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "property-info-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementCallCount(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "call-count")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementCallCountNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "call-count-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementCallParameters(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "call-parameters")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementCallParametersNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "call-parameters-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementApparentShape(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "apparent-shape")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementApparentShapeNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "apparent-shape-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementBaseShapes(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "base-shapes")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementBaseShapesNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "base-shapes-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementReleasedHandleNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "released-handle-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementReleasedRegistry(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "released-registry")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementReleasedRegistryNative(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "released-registry-native")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}

func TestProduct_VolumeAgreementVolumeSource(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "volume-source")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
func TestProduct_VolumeAgreementReleasedSource(test *testing.T) {
	test.Parallel()
	started := time.Now()
	volumeAgreementFetch(test, "released-source")
	test.Logf("product elapsed=%.6fs", time.Since(started).Seconds())
}
