package native

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestIrTypeTags(test *testing.T) {
	test.Parallel()
	contents, readFileError := native_runtime.Sources.ReadFile("c/adamic.h")
	if readFileError != nil {
		test.Fatal(readFileError)
	}
	body := regexp.MustCompile(`(?s)enum adamic_ir_type\s*\{([^}]+)\};`).FindStringSubmatch(string(contents))
	if body == nil {
		test.Fatal("missing C IR enum")
	}
	var definitions [][]string
	for _, line := range strings.Split(strings.TrimSpace(body[1]), "\n") {
		definition := regexp.MustCompile(`^\s*adamic_ir_([A-Za-z0-9]+)\s*=\s*([0-9]+),\s*$`).FindStringSubmatch(line)
		if definition == nil {
			test.Fatalf("unrecognized C IR declaration %q", line)
		}
		definitions = append(definitions, definition)
	}
	tags := ir.TypeTags()
	seen := map[string]bool{}
	for _, definition := range definitions {
		name := definition[1]
		number, atoiError := strconv.Atoi(definition[2])
		if atoiError != nil {
			test.Fatal(atoiError)
		}
		tag, exists := tags[name]
		if !exists || seen[name] {
			test.Fatalf("unknown or duplicate C IR tag %s", name)
		}
		seen[name] = true
		if int(tag) != number {
			test.Errorf("%s: C=%d Go=%d", name, number, tag)
		}
	}
	for name := range tags {
		if !seen[name] {
			test.Errorf("missing C IR tag %s", name)
		}
	}
}
