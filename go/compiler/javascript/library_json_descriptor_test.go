package javascript

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestJsonDescriptorsBuiltOnce(test *testing.T) {
	test.Parallel()
	number := ir.JsonDecodeSchema{Nodes: []ir.JsonDecodeNode{{Kind: "number", Of: ir.Number, Expected: "number"}}}
	text := ir.JsonDecodeSchema{Nodes: []ir.JsonDecodeNode{{Kind: "string", Of: ir.String, Expected: "string"}}}
	program := &ir.Program{Source: "schemas.a", Strings: []string{"3", "text"}, Main: []ir.Statement{
		ir.WriteLine{Value: ir.JsonEncode{Value: ir.NumberConstant{Value: 3}, Schema: number}},
		ir.WriteLine{Value: ir.JsonDecode{Text: ir.StringConstant{Index: 0}, Schema: number}},
		ir.WriteLine{Value: ir.JsonEncode{Value: ir.NumberConstant{Value: 4}, Schema: number}},
		ir.WriteLine{Value: ir.JsonEncode{Value: ir.StringConstant{Index: 1}, Schema: text}},
		ir.WriteLine{Value: ir.JsonDecode{Text: ir.StringConstant{Index: 1}, Schema: text}},
	}}
	// A platform witness checks object identity across decode/encode calls.
	runtime := "const seen=new Set(); const visit=(v,s)=>{const before=seen.has(s);seen.add(s);return before?'same':'new';}; export const decodeJson=visit,encodeJson=visit; export const fileStatus=()=>{},panic=()=>{},programArguments=()=>{},readBinaryFile=()=>{},readDirectory=()=>{},readTextFile=()=>{},utf8At=()=>{},utf8ByteLength=()=>{},writeTextFile=()=>{};"
	output := strings.Replace(JavaScript(program), "from 'adamic'", "from "+quote("data:text/javascript,"+runtime), 1)
	if strings.Count(output, "const adamicJsonSchema_") != 2 || strings.Count(output, `{"nodes":`) != 2 {
		test.Fatalf("schemas not deduplicated:\n%s", output)
	}
	if _, lookPathError := exec.LookPath("node"); lookPathError != nil {
		test.Skipf("missing Node identity witness: %v", lookPathError)
	}
	result, combinedOutputError := exec.Command("node", "--input-type=module", "-e", output).CombinedOutput()
	if combinedOutputError != nil || string(result) != "new\nsame\nsame\nnew\nsame\n" {
		test.Fatalf("descriptor identities: %v\n%s", combinedOutputError, result)
	}
	// Reallocating even the descriptor root defeats the runtime's WeakMap.
	mutated := regexp.MustCompile(`, (adamicJsonSchema_[0-9]+)\)`).ReplaceAllString(output, ", {...$1})")
	result, combinedOutputError = exec.Command("node", "--input-type=module", "-e", mutated).CombinedOutput()
	if combinedOutputError != nil || string(result) != "new\nnew\nnew\nnew\nnew\n" {
		test.Fatalf("identity mutant failed to execute: %v\n%s", combinedOutputError, result)
	}
	test.Log("per-call descriptor allocation mutant caught by Node object identity")

}

// A program that never decodes or encodes JSON carries nothing of it but the two names in the import of
// adamic: no schema descriptor and no call. Stated as a property rather than a pinned hash of the whole
// output, so a change to the rest of the emitter never reds it.
func TestWithoutJsonCarriesOnlyTheImport(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Source: "01_hello.ts", Strings: []string{
		"In dedication, with gratitude, to Kenneth Lane Thompson, whose work we stand on. - Kirk and Ahra",
	}, Main: []ir.Statement{ir.WriteLine{Value: ir.StringConstant{Index: 0}}}}
	code := JavaScript(program)
	if strings.Contains(code, "adamicJsonSchema_") {
		test.Errorf("a program without JSON carries a schema descriptor:\n%s", code)
	}
	for _, name := range []string{"encodeJson", "decodeJson"} {
		if count := strings.Count(code, name); count != 1 {
			test.Errorf(
				"%s appears %d times in a program without JSON, want once, in the import:\n%s",
				name,
				count,
				code,
			)
		}
	}
}
