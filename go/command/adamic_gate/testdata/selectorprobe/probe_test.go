package selectorprobe

import "testing"

func TestParent(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"go/tests/oracle/testdata/a.a", "go/tests/oracle/testdata/aXa", "go/tests/oracle/testdata/b+.a", "go/compiler/load/testdata/0.1/compile/main.a", "go/compiler/load/testdata/0X1/compile/extra.a", "go/compiler/load/testdata/0X1/compile/main.a"} {
		t.Run(name, func(t *testing.T) { t.Parallel() })
	}
}
func TestParentExtra(t *testing.T) {}
func TestOther(t *testing.T)       {}
