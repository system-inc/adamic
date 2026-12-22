// Package heard is a scaffold probe, never landed: each test reads one tracked file one way, so the test log says which
// ways it hears.
package heard

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// atInit is read as the binary starts, before go's testing opens the log.
var atInit, atInitError = os.ReadFile("../../THIRD_PARTY_NOTICES.md")

func TestOwnFile(test *testing.T) {
	if _, readError := os.ReadFile("testdata/own.txt"); readError != nil {
		test.Fatal(readError)
	}
}

func TestPlantedUndeclaredRead(test *testing.T) {
	if _, readError := os.ReadFile("../../README.md"); readError != nil {
		test.Fatal(readError)
	}
}

func TestReadAfterChdir(test *testing.T) {
	test.Chdir("../..")
	if _, readError := os.ReadFile("tsconfig.json"); readError != nil {
		test.Fatal(readError)
	}
}

func TestChildRead(test *testing.T) {
	if runError := exec.Command("cat", "../../LICENSE-MIT").Run(); runError != nil {
		test.Fatal(runError)
	}
}

func TestRawRead(test *testing.T) {
	descriptor, openError := syscall.Open("../../LICENSE-APACHE", syscall.O_RDONLY, 0)
	if openError != nil {
		test.Fatal(openError)
	}
	if closeError := syscall.Close(descriptor); closeError != nil {
		test.Fatal(closeError)
	}
}

func TestInitRead(test *testing.T) {
	if atInitError != nil || len(atInit) == 0 {
		test.Fatal(atInitError)
	}
	// Long enough that the second package's binary runs beside this one.
	time.Sleep(2 * time.Second)
}
