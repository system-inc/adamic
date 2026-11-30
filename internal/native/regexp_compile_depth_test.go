package native

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/native_runtime"
	reference "github.com/system-inc/adamic/internal/regexp"
)

// The runtime compiler's walks and its V8 check keep their depth in heap
// frames (#vt5112a), so a pattern nested this deep compiles in constant C
// stack. Each shape is built from its parts: head, then open repeated one
// fewer times than the depth, then middle, then close repeated depth times,
// then tail.
const runtimeCompilerNesting = 10000

type runtimeDepthShape struct {
	name, head, open, middle, close, tail, flags, input string
}

// Each shape reaches walks the others don't. optional nests (?:...)? around
// one capture, so the V8 check passes through a quantifier and a group per
// level and every quantifier clears that capture. named nests capturing
// groups around two same-named captures in one disjunction and a reference
// to them, so the reference, duplicate-name and name-pair walks and the name
// collection run the whole depth. class nests v-mode classes under one
// negation, so the strings check, the V8 class check and the class compiler
// run the whole depth.
var runtimeDepthShapes = []runtimeDepthShape{
	{name: "optional", head: "(?:", open: "(?:", middle: "(a)", close: ")?", input: "a"},
	{name: "named", head: "(", open: "(", middle: "(?<n>a)|(?<n>b)", close: ")", tail: `\k<n>`, input: "bb"},
	{name: "class", head: "[^", open: "[", middle: "a", close: "]", flags: "v", input: "ab"},
}

func (shape runtimeDepthShape) pattern(depth int) string {
	return shape.head + strings.Repeat(shape.open, depth-1) + shape.middle + strings.Repeat(shape.close, depth) + shape.tail
}

// The program builds the pattern itself, so its source stays small, compiles
// it through the public constructor in the cached compiler archive, writes
// status 0 and the program as the bytecode identity test does, then the exec
// result as its length and each element's hex, u for undefined.
func runtimeDepthProgram(shape runtimeDepthShape, depth int) string {
	var c strings.Builder
	c.WriteString("#define ADAMIC_REGEXP_RUNTIME_COMPILER 1\n#include \"adamic.h\"\n#include <stdio.h>\n#include <stdlib.h>\n#include <string.h>\n")
	c.WriteString(runtimeBytecodeWriter)
	c.WriteString(`static void put(char *out,size_t *at,const char *part){size_t n=strlen(part);memcpy(out+*at,part,n);*at+=n;}
static adamic_string *string_of(const char *bytes){size_t n=strlen(bytes);adamic_string *value=adamic_string_allocate(n);memcpy((char *)value->bytes,bytes,n);return value;}
int main(int argc,char **argv){adamic_start(argc,argv);
`)
	fmt.Fprintf(&c, " const size_t depth=%d;const char *head=%s,*opening=%s,*middle=%s,*closing=%s,*tail=%s;\n", depth, cString(shape.head), cString(shape.open), cString(shape.middle), cString(shape.close), cString(shape.tail))
	fmt.Fprintf(&c, " adamic_string *flags=string_of(%s),*input=string_of(%s);\n", cString(shape.flags), cString(shape.input))
	c.WriteString(` size_t length=strlen(head)+(depth-1)*strlen(opening)+strlen(middle)+depth*strlen(closing)+strlen(tail),at=0;
 adamic_string *pattern=adamic_string_allocate(length);char *out=(char *)pattern->bytes;
 put(out,&at,head);for(size_t i=1;i<depth;i++)put(out,&at,opening);put(out,&at,middle);for(size_t i=0;i<depth;i++)put(out,&at,closing);put(out,&at,tail);
 adamic_object *r=adamic_regex_compile_new(pattern,flags);adamic_release(pattern);adamic_release(flags);if(r==NULL)adamic_uncaught();
 number(0);program(r->slots[0].reference);
 adamic_array *m=adamic_regex_exec(r,input);
 if(m==NULL)printf("null");
 else{printf("%zu",(size_t)m->length);for(size_t i=0;i<m->length;i++){adamic_string *s=m->elements[i].reference;if(s==NULL){printf(",u");continue;}putchar(',');for(size_t k=0;k<s->length;k++)printf("%02x",(unsigned char)s->bytes[k]);}}
 putchar('\n');adamic_release(m);adamic_release(input);adamic_release(r);return 0;}
`)
	return c.String()
}

// Node's answer in the program's form, or its thrown error after THROW.
func runtimeDepthNode(t *testing.T, shape runtimeDepthShape, depth int) string {
	t.Helper()
	script := fmt.Sprintf(`const [head,open,middle,close,tail,flags,input]=%s;
const pattern=head+open.repeat(%d)+middle+close.repeat(%d)+tail;
try{const m=new RegExp(pattern,flags).exec(input);console.log(m===null?'null':[m.length,...Array.from(m,s=>s===undefined?'u':Buffer.from(s).toString('hex'))].join(','));}
catch(e){console.log('THROW '+e.name+': '+e.message);}`,
		jsArray(shape.head, shape.open, shape.middle, shape.close, shape.tail, shape.flags, shape.input), depth-1, depth)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, "node", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("Node: %v %s", err, output)
	}
	return string(output)
}

func jsArray(values ...string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = jsQuote(value)
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

func runtimeCompilerDepth(t *testing.T, shape runtimeDepthShape, options native_runtime.Options) {
	t.Helper()
	depth := runtimeCompilerNesting
	pattern := shape.pattern(depth)
	compiled, err := reference.Compile(pattern, shape.flags)
	if err != nil {
		t.Fatalf("Go's compiler refuses the %d-deep %s pattern: %v", depth, shape.name, err)
	}
	if err := compiled.NativeCompatibility(); err != nil {
		t.Fatalf("Go's V8 check refuses the %d-deep %s pattern: %v", depth, shape.name, err)
	}
	wire, err := compiled.NativeBytecodeSnapshot()
	if err != nil {
		t.Fatalf("Go's snapshot: %v", err)
	}
	want := append(binary.LittleEndian.AppendUint64(nil, 0), wire...)
	node := runtimeDepthNode(t, shape, depth)
	binaryPath := filepath.Join(t.TempDir(), "depth")
	if err := Build(runtimeDepthProgram(shape, depth), binaryPath, options); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, binaryPath)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		lines := strings.SplitN(stderr.String(), "\n", 16)
		if len(lines) > 15 {
			lines = lines[:15]
		}
		t.Fatalf("the %d-deep %s pattern: %v\n%s", depth, shape.name, err, strings.Join(lines, "\n"))
	}
	got := stdout.Bytes()
	if len(got) < len(want) || !bytes.Equal(got[:len(want)], want) {
		at := 0
		for at < len(want) && at < len(got) && want[at] == got[at] {
			at++
		}
		t.Fatalf("the %d-deep %s pattern's bytecode differs from Go's at byte %d of %d (C wrote %d)", depth, shape.name, at, len(want), len(got))
	}
	match := string(got[len(want):])
	if strings.HasPrefix(node, "THROW ") {
		// The other engine's own compiler runs out of stack on some deep
		// patterns; any other refusal of a pattern Go and native accept is a
		// divergence.
		if !strings.Contains(node, "Maximum call stack size exceeded") && !strings.Contains(node, "too large") {
			t.Fatalf("Node refuses the %d-deep %s pattern that Go and native accept: %s", depth, shape.name, strings.TrimSpace(node))
		}
		t.Logf("Node doesn't answer the %d-deep %s pattern (%s); native matched %.60s", depth, shape.name, strings.TrimSpace(node), match)
	} else if match != node {
		t.Fatalf("the %d-deep %s pattern's match: Node %.200q, native %.200q", depth, shape.name, node, match)
	}
	t.Logf("the %d-deep %s pattern compiles to Go's %d bytes", depth, shape.name, len(wire))
}

func TestRegExpRuntimeCompilerDepth(t *testing.T) {
	t.Parallel()
	for _, shape := range runtimeDepthShapes {
		for _, build := range []struct {
			name    string
			options native_runtime.Options
		}{{"release", native_runtime.Options{Release: true}}, {"sanitized", native_runtime.Options{Sanitize: true}}} {
			t.Run(shape.name+"/"+build.name, func(t *testing.T) {
				t.Parallel()
				runtimeCompilerDepth(t, shape, build.options)
			})
		}
	}
}
