package moduleformat

import "testing"

// Not parallel: test.Setenv sets CENSUS_MODULE_FORMAT in the shared process environment.
func TestDeclaredFormats(test *testing.T) {
	for _, row := range []struct{ input, name, value string }{
		{"", "CommonJSBundle", "CommonJSBundle"},
		{"CommonJSBundle", "CommonJSBundle", "CommonJSBundle"},
		{"EcmaScript", "EcmaScript", ""},
	} {
		test.Setenv("CENSUS_MODULE_FORMAT", row.input)
		if Name() != row.name || Resolve("CommonJSBundle", "") != row.value {
			test.Fatal(row)
		}
	}
}

// Not parallel: test.Setenv sets CENSUS_MODULE_FORMAT in the shared process environment.
func TestUnknownFormatFails(test *testing.T) {
	test.Setenv("CENSUS_MODULE_FORMAT", "commonjs")
	defer func() {
		if recover() == nil {
			test.Fatal("unknown format accepted")
		}
	}()
	Name()
}
