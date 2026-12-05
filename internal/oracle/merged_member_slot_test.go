package oracle

import (
	"path/filepath"
	"testing"
)

func TestMergedMemberSlot(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct {
		name, stdout, stop string
	}{
		{name: "write", stdout: "m/string a,f\n"},
		{name: "optional", stdout: "undefined a\n"},
		{
			name: "required", stdout: "undefined\n",
			stop: "adamic: panic: field read failed: m.g (class Merged, interface merge) is not initialized; expected string, found missing\n",
		},
		{
			name:   "own_keys",
			stdout: "false {\"a\":1} a undefined\ntrue {\"a\":1,\"f\":\"m\"} a,f m\n",
		},
		{
			name: "interface_extends_required", stdout: "NaN\n",
			stop: "adamic: panic: field read failed: new Merged().b (class Merged, interface merge) is not initialized; expected number, found missing\n",
		},
		{name: "interface_extends_write", stdout: "6\n"},
		{name: "constructor", stdout: "undefined a\nm a,f\n"},
		{name: "inherited", stdout: "undefined a,b\nm a,b,f\n"},
		{name: "ordinary_optional", stdout: "a,f true {\"a\":1}\na,f true {\"a\":1,\"f\":\"m\"}\n"},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/merged_member_slot", pin.name+".ts"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			want := run{stdout: []byte(pin.stdout)}
			if diff := disagreement(want, node); diff != "" {
				test.Fatalf("Node: %s, got %s", diff, checkedNamesShown(node))
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			// This ruled stop diverges from Node, which reads undefined.
			if pin.stop != "" {
				want = run{exitCode: 70, stderr: []byte(pin.stop)}
			}
			native, _ := natively(test, program)
			for _, backend := range []struct {
				name string
				got  run
			}{
				{"native", native},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				if diff := disagreement(want, backend.got); diff != "" {
					test.Errorf("%s: %s, got %s", backend.name, diff, checkedNamesShown(backend.got))
				} else {
					test.Logf("%s: %s", backend.name, checkedNamesShown(backend.got))
				}
			}
		})
	}
}
