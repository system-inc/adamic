// Package oracles owns the compiler-free Go oracle products for this port.
package oracles

import (
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/buildcache"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var producer bool

func Helpers(test *testing.T) string {
	test.Helper()
	root, _ := filepath.Abs("../../../../cohere")
	side, _ := filepath.Abs("testdata/oracle.go")
	catalog, _ := filepath.Abs("testdata/catalog.go")
	descriptors, _ := filepath.Abs("testdata/descriptors.go")
	virtual := filepath.Join(root, "adamic_helper_oracle.go")
	// Retain the typed registrations for the descriptor oracle before Entry erases the decoder type.
	registerPath := filepath.Join(root, "internal/lint/rule/register.go")
	register, readError := os.ReadFile(registerPath)
	if readError != nil {
		test.Fatal(readError)
	}
	anchor := "func Register(registrations ...Registrant) {"
	if strings.Count(string(register), anchor) != 1 {
		test.Fatal("registration capture anchor changed")
	}
	captured := strings.Replace(
		string(register),
		anchor,
		anchor+"\n\tAdamicRegistrations = append(AdamicRegistrations, registrations...)",
		1,
	)
	capturedPath, _ := filepath.Abs("testdata/register_capture.go")
	stored, readError := os.ReadFile(capturedPath)
	if readError != nil {
		test.Fatal(readError)
	}
	if string(stored) != captured {
		test.Fatal("registration capture overlay differs from pinned register.go")
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": map[string]string{
		registerPath: capturedPath,
		filepath.Join(
			root,
			"internal/lint/rule/adamic_bridge.go",
		): filepath.Join(filepath.Dir(descriptors), "rule_bridge.go"),
		virtual: side,
		filepath.Join(root, "policy/adamic_helpers.go"):     catalog,
		filepath.Join(root, "adamic_helper_descriptors.go"): descriptors,
	}})
	path := filepath.Join(test.TempDir(), "overlay.json")
	if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// Cohere with the oracle laid over it is a product built ahead, keyed through the overlay (#5qykzj5).
	return stock(
		test,
		"go-oracle-owner-v1",
		virtual+" "+filepath.Join(root, "adamic_helper_descriptors.go"),
		[]string{"-overlay=" + path},
	)
}

// stock is the identical stock request in owners and finders; only the owner builds.
func stock(test testing.TB, output, packagePath string, arguments []string, environment ...string) string {
	test.Helper()
	if producer {
		return buildcache.GoBuildIn(test, "cohere", output, packagePath, arguments, environment...)
	}
	inputs, goBuildInInputsError := buildcache.GoBuildInInputs(
		"cohere",
		output,
		packagePath,
		arguments,
		nil,
		environment...,
	)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	directory := buildcache.BuiltElsewhere(
		test,
		"Go oracle",
		inputs,
		"stage1/cohere/lint/helpers/oracles owners",
		func(string) error { return fmt.Errorf("settle the oracle owner first") },
	)
	return filepath.Join(directory, output)
}
