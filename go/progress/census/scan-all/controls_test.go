package scan_all

import (
	"os"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/internal/bounded_run"
)

func scanAllControl(test *testing.T, name string) {
	test.Helper()
	binary, production := scanAllProduct(test, true), scanAllProduct(test, false)
	command, release := bounded_run.Command(55*time.Second, "python3", "controls.py", name)
	defer release()
	command.Env = append(os.Environ(), "SCAN_ALL_BINARY="+binary, "SCAN_ALL_PRODUCTION="+production)
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("%s: %v\n%s", name, combinedOutputError, output)
	}
	test.Logf("%s", output)
}

func TestScanAllCountStopAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "count-stop")
}
func TestScanAllCountCleanAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "count-clean")
}
func TestScanAllRestStopAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "rest-stop")
}
func TestScanAllRestCleanAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "rest-clean")
}
func TestScanAllRecordStopAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "record-stop")
}
func TestScanAllRecordCleanAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "record-clean")
}
func TestScanAllCycleStopAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "cycle-stop")
}
func TestScanAllCycleCleanAfterEarlierScanStop(test *testing.T) {
	test.Parallel()
	scanAllControl(test, "cycle-clean")
}
