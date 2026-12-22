// Package second is a scaffold probe, never landed: a second package running beside heard, whose TestMain reads before
// it runs its tests.
package second

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestMain(tests *testing.M) {
	if _, readError := os.ReadFile("../../CLAUDE.md"); readError != nil {
		fmt.Println(readError)
		os.Exit(1)
	}
	os.Exit(tests.Run())
}

func TestSecondRead(test *testing.T) {
	time.Sleep(time.Second)
	if _, readError := os.ReadFile("../../Adamic.md"); readError != nil {
		test.Fatal(readError)
	}
	time.Sleep(2 * time.Second)
}
