package type_aware

import "testing"

func TestProduct_VolumeGuardStage0(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "stage0")
}

func TestProduct_VolumeGuardOracle(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "oracle")
}

func TestProduct_VolumeGuardArchiveChecker(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "archive-checker")
}

func TestProduct_VolumeGuardArchiveCheckerAsan(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "archive-checker-asan")
}

func TestProduct_VolumeGuardArchiveStrictThisChecker(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "archive-strict-this-checker")
}

func TestProduct_VolumeGuardVolume(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "volume")
}

func TestProduct_VolumeGuardVolumeAsan(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "volume-asan")
}

func TestProduct_VolumeGuardStrictThisNative(test *testing.T) {
	test.Parallel()
	volumeGuardProduct(volumeGuardPreparationHarness(test), "strict-this-native")
}
