package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The ruled guard needs every other own-enumerability road closed too. Both backends use this
// lowering pass; an admitted road here needs a new representation proof before either may run it.
func TestJsonErrorEnumerableRoadsRefuse(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, body, stdout, refusal string }{
		{
			"define_name",
			"Object.defineProperty(e, 'name', {value: 'X', enumerable: true});",
			"{\"name\":\"X\"}\n",
			"Adamic 0.1 refuses Object.defineProperty; property descriptors can change the presence, type or access behavior of fields; Adamic fields have a fixed shape and are plain loads and stores",
		},
		{
			"define_message",
			"Object.defineProperty(e, 'message', {value: 'y', enumerable: true});",
			"{\"message\":\"y\"}\n",
			"Adamic 0.1 refuses Object.defineProperty; property descriptors can change the presence, type or access behavior of fields; Adamic fields have a fixed shape and are plain loads and stores",
		},
		{
			"assign_name",
			"Object.assign(e, {name: 'X'});",
			"{\"name\":\"X\"}\n",
			"stage 0 can't lower Object.assign on a shape not proven by a plain literal or its const binding yet",
		},
		{
			"spread",
			"const copy = {...e}; console.log(`${copy instanceof Error}`); console.log(JSON.stringify(copy) ?? '<undefined>');",
			"false\n{}\n{}\n",
			"stage 0 can't lower object spread of Error storage with non-enumerable properties; copy the desired fields explicitly yet",
		},
		{
			"reflect_set",
			"Reflect.set(e, 'name', 'X');",
			"{\"name\":\"X\"}\n",
			"stage 0 can't lower a namespace member without a lowered binding yet",
		},
		{
			"reflect_define",
			"Reflect.defineProperty(e, 'name', {value: 'X', enumerable: true});",
			"{\"name\":\"X\"}\n",
			"stage 0 can't lower a namespace member without a lowered binding yet",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), probe.name+".a")
			source := "const e = new Error('x');\n" +
				probe.body +
				"\nconsole.log(JSON.stringify(e) ?? '<undefined>');\n"
			if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			truth := onNode(test, path)
			if why := disagreement(run{stdout: []byte(probe.stdout)}, truth); why != "" {
				test.Fatalf("Node: %s: %#v", why, truth)
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil || !strings.Contains(loweredError.Error(), probe.refusal) {
				test.Fatalf("own-enumerability road lost its refusal %q: %v", probe.refusal, loweredError)
			}
			test.Log(loweredError)
		})
	}
}
