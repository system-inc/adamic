package type_aware

import "testing"

func TestProduct_VolumeNativeAsan(test *testing.T) {
	test.Parallel()
	typeAwareNativeProduct(typeAwareProductHarness(test), "volume-asan", "volume_suite.ts", true)
}

func TestProduct_ProfileControlsNativeAsan(test *testing.T) {
	test.Parallel()
	volumeProfileControlProduct(test, true)
}
