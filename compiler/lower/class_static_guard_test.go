package lower

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/system-inc/adamic/compiler/ir"
	"github.com/system-inc/adamic/compiler/native"
	"github.com/system-inc/adamic/compiler/native_runtime"
)

const staticSideEffectSource = `class Box { static { console.log('static side effect'); } } console.log('done');`

func TestClassStaticInitializerCallIsEmitted(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, staticSideEffectSource)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	initializer := -1
	for index, function := range program.Functions {
		if function.Name == "Box_static_initialize" {
			if initializer != -1 {
				test.Fatal("duplicate static initializer")
			}
			initializer = index
		}
	}
	if initializer == -1 {
		test.Fatal("static initializer function is missing")
	}
	calls := 0
	for index, statement := range program.Main {
		evaluate, ok := statement.(ir.Evaluate)
		if !ok {
			continue
		}
		call, ok := evaluate.Value.(ir.Call)
		if !ok || call.Function != initializer {
			continue
		}
		calls++
		if index == 0 || len(call.Arguments) != 1 {
			test.Fatal("static initializer must receive the allocated class object")
		}
		receiver, ok := call.Arguments[0].(ir.Read)
		allocation, allocated := program.Main[index-1].(ir.Declare)
		if !ok || !allocated || allocation.Local != receiver.Local || receiver.Of != ir.Object {
			test.Fatal("static initializer must run immediately after its class object allocation")
		}
		if _, ok := allocation.Value.(ir.ObjectLiteral); !ok {
			test.Fatal("static initializer receiver is not a class object allocation")
		}
	}
	if calls != 1 {
		test.Fatalf("static initializer call count = %d, want 1", calls)
	}
}

func TestClassStaticSideEffectMatchesNode(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNode(test, staticSideEffectSource)
	directory := test.TempDir()
	run := func(name, executable string, arguments ...string) []byte {
		test.Helper()
		timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		command := exec.CommandContext(timeoutContext, executable, arguments...)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		stdout, outputError := command.Output()
		if outputError != nil || stderr.Len() != 0 {
			test.Fatalf("%s: error %v, stdout %q, stderr %q", name, outputError, stdout, stderr.Bytes())
		}
		return stdout
	}
	want := []byte("static side effect\ndone\n")
	binary := filepath.Join(directory, "native")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	if got := run("native backend with ASan/UBSan", binary); !bytes.Equal(got, want) {
		test.Errorf("native backend stdout = %q, source Node = %q", got, want)
	}
}
