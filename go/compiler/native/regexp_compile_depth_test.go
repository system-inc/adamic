package native

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	reference "github.com/system-inc/adamic/go/internal/regexp"
	"github.com/system-inc/adamic/go/internal/wasitest"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Every pass of the runtime compiler keeps its depth in heap frames: the walks
// and the V8 check since #vt5112a's wave 1, the parser's group and class
// descents and the bytecode compiler since its wave 2. So each shape compiles
// 10,000 levels deep on every build, wasm32's 128 KiB stack among them, which
// it reaches by linking through WasiLinkFlags as an emitted program does.
const runtimeCompilerNesting = 10000

// Each shape is built from its parts: head, then open repeated one fewer
// times than the depth, then middle, then close repeated depth times, then
// tail.
type runtimeDepthShape struct {
	name, head, open, middle, close, tail, flags, input string
}

// Each shape reaches walks the others don't. optional nests (?:...)? around
// one capture, so the V8 check passes through a quantifier and a group per
// level and every quantifier clears that capture. named nests capturing
// groups around two same-named captures in one disjunction and a reference
// to them, so the reference, duplicate-name and name-pair walks and the name
// collection run the whole depth. class nests v-mode classes under one
// negation, so the parser's class descent, the strings check, the V8 class
// check and the class compiler run the whole depth; the bytecode compiler
// doesn't nest on a class. optional and named run the parser's group descent
// and the bytecode compiler the whole depth.
var runtimeDepthShapes = []runtimeDepthShape{
	{
		name:   "optional",
		head:   "(?:",
		open:   "(?:",
		middle: "(a)",
		close:  ")?",
		input:  "a",
	},
	{
		name:   "named",
		head:   "(",
		open:   "(",
		middle: "(?<n>a)|(?<n>b)",
		close:  ")",
		tail:   `\k<n>`,
		input:  "bb",
	},
	{
		name:   "class",
		head:   "[^",
		open:   "[",
		middle: "a",
		close:  "]",
		flags:  "v",
		input:  "ab",
	},
}

type runtimeDepthBuildKind struct {
	name    string
	options native_runtime.Options
}

var runtimeDepthBuilds = []runtimeDepthBuildKind{
	{"release", native_runtime.Options{Release: true}},
	{"sanitized", native_runtime.Options{Sanitize: true}},
}

// wasm32's leg, run when ADAMIC_TEST_WASI opts in. BuildFlags links it through
// WasiLinkFlags, so its stack is 128 KiB and placed first, and a pass that
// still recursed once per level would trap there rather than answer.
var runtimeDepthWasi = runtimeDepthBuildKind{"wasm32", native_runtime.Options{Target: "wasm32-wasi"}}

func (shape runtimeDepthShape) pattern(depth int) string {
	return shape.head +
		strings.Repeat(shape.open, depth-1) +
		shape.middle +
		strings.Repeat(shape.close, depth) +
		shape.tail
}

// The C that builds the shape's pattern at the depth in argv[1], so one
// binary serves every depth and its source stays small.
func runtimeDepthPattern(shape runtimeDepthShape) string {
	var builder strings.Builder
	builder.WriteString(
		`static void put(char *out,size_t *at,const char *part){size_t n=strlen(part);memcpy(out+*at,part,n);*at+=n;}
static adamic_string *string_of(const char *bytes){size_t n=strlen(bytes);adamic_string *value=adamic_string_allocate(n);memcpy((char *)value->bytes,bytes,n);return value;}
`,
	)
	fmt.Fprintf(
		&builder,
		"static const char *head=%s,*opening=%s,*middle=%s,*closing=%s,*tail=%s,*flag_text=%s,*input_text=%s;\n",
		cString(shape.head),
		cString(shape.open),
		cString(shape.middle),
		cString(shape.close),
		cString(shape.tail),
		cString(shape.flags),
		cString(shape.input),
	)
	builder.WriteString(`static char *build(size_t depth,size_t *length){
 *length=strlen(head)+(depth-1)*strlen(opening)+strlen(middle)+depth*strlen(closing)+strlen(tail);
 char *out=malloc(*length+1);if(out==NULL)exit(3);size_t at=0;
 put(out,&at,head);for(size_t i=1;i<depth;i++)put(out,&at,opening);put(out,&at,middle);for(size_t i=0;i<depth;i++)put(out,&at,closing);put(out,&at,tail);
 return out;
}
`)
	return builder.String()
}

const runtimeDepthIncludes = "#define ADAMIC_REGEXP_RUNTIME_COMPILER 1\n#include \"adamic.h\"\n#include \"regexp_compile_v8.h\"\n#include <stdio.h>\n#include <stdlib.h>\n#include <string.h>\n"

// Compiles through the public constructor, then writes status 0 and the
// program as the bytecode identity test does, then the exec result as its
// length and each element's hex, u for undefined.
func runtimeDepthConstructorProgram(shape runtimeDepthShape) string {
	return runtimeDepthIncludes +
		runtimeBytecodeWriter +
		runtimeDepthPattern(shape) +
		`int main(int argc,char **argv){adamic_start(argc,argv);
 size_t length;char *bytes=build(strtoull(argv[1],NULL,10),&length);
 adamic_string *pattern=adamic_string_allocate(length);memcpy((char *)pattern->bytes,bytes,length);free(bytes);
 adamic_string *flags=string_of(flag_text),*input=string_of(input_text);
 adamic_object *r=adamic_regex_compile_new(pattern,flags);adamic_release(pattern);adamic_release(flags);if(r==NULL)adamic_uncaught();
 number(0);program(r->slots[0].reference);
 adamic_array *m=adamic_regex_exec(r,input);
 if(m==NULL)printf("null");
 else{printf("%zu",(size_t)m->length);for(size_t i=0;i<m->length;i++){adamic_string *s=m->elements[i].reference;if(s==NULL){printf(",u");continue;}putchar(',');for(size_t k=0;k<s->length;k++)printf("%02x",(unsigned char)s->bytes[k]);}}
 putchar('\n');adamic_release(m);adamic_release(input);adamic_release(r);return 0;}
`
}

// Every pass of the compiler, the parser, the V8 check and the bytecode
// compiler, on a thread whose stack is far smaller than one C frame per level
// needs, so it passes only if each pass walks in constant stack. The program
// is written out on the main thread, since the writer isn't the compiler.
const runtimeDepthCompilerStack = 256 << 10

func runtimeDepthStackProgram(shape runtimeDepthShape) string {
	return runtimeDepthIncludes +
		"#include <pthread.h>\n" +
		runtimeBytecodeWriter +
		runtimeDepthPattern(shape) +
		fmt.Sprintf(`typedef struct {
 char *bytes;size_t length;adamic_regex_parse_result result;adamic_regex_program *program;
} compilation;
static void *compile(void *argument){compilation *c=argument;
 adamic_regex_parse_native((const unsigned char *)c->bytes,c->length,(const unsigned char *)flag_text,strlen(flag_text),&c->result);
 if(c->result.status==0)c->program=adamic_regex_compile_checked(&c->result);
 return c;}
int main(int argc,char **argv){adamic_start(argc,argv);
 compilation c={0};c.bytes=build(strtoull(argv[1],NULL,10),&c.length);
 pthread_attr_t attributes;pthread_t thread;void *compiled=NULL;
 if(pthread_attr_init(&attributes)!=0||pthread_attr_setstacksize(&attributes,%d)!=0||pthread_create(&thread,&attributes,compile,&c)!=0||pthread_join(thread,&compiled)!=0){fprintf(stderr,"thread\n");return 1;}
 free(c.bytes);
 if(c.program==NULL){fprintf(stderr,"compile status %%d\n",c.result.status);return 1;}
 number(0);program(c.program);
 adamic_regex_parse_free(&c.result);return 0;}
`, runtimeDepthCompilerStack)
}

func runtimeDepthBuild(test *testing.T, source string, options native_runtime.Options) string {
	test.Helper()
	headers, absolutePathError := filepath.Abs("../native_runtime/c")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	flags := append(native_runtime.Flags(options), "-DADAMIC_REGEXP_RUNTIME_COMPILER=1", "-I", headers)
	binaryPath := filepath.Join(test.TempDir(), "depth")
	if buildFlagsError := BuildFlags(source, binaryPath, options, flags); buildFlagsError != nil {
		test.Fatal(buildFlagsError)
	}
	return binaryPath
}

// The program's output at a depth, or its failure with the head of its
// diagnostics, where a sanitizer names the frame that overflowed and wasm32
// its trap. A wasm32 module runs under node:wasi, as the constructor archive's
// wasm32 witnesses do.
func runtimeDepthRun(
	test *testing.T,
	binaryPath string,
	options native_runtime.Options,
	depth int,
) ([]byte, error) {
	command := exec.CommandContext(test.Context(), binaryPath, strconv.Itoa(depth))
	if options.Target == "wasm32-wasi" {
		// Reads: go/tests/oracle/node/wasi.mjs
		command = exec.CommandContext(
			test.Context(),
			"node",
			"--disable-warning=ExperimentalWarning",
			"../../tests/oracle/node/wasi.mjs",
			binaryPath,
			strconv.Itoa(depth),
		)
	}
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if runError := child_guard.CaptureTo(test_deadline.Context(test), command, &stdout, &stderr); runError != nil {
		lines := strings.SplitN(stderr.String(), "\n", 16)
		if len(lines) > 15 {
			lines = lines[:15]
		}
		return nil, fmt.Errorf("%w\n%s", runError, strings.Join(lines, "\n"))
	}
	return stdout.Bytes(), nil
}

// Go's status 0 and program for the shape at the depth.
func runtimeDepthWant(test *testing.T, shape runtimeDepthShape, depth int) []byte {
	test.Helper()
	compiled, compileError := reference.Compile(shape.pattern(depth), shape.flags)
	if compileError != nil {
		test.Fatalf("Go's compiler refuses the %d-deep %s pattern: %v", depth, shape.name, compileError)
	}
	if nativeCompatibilityError := compiled.NativeCompatibility(); nativeCompatibilityError != nil {
		test.Fatalf("Go's V8 check refuses the %d-deep %s pattern: %v", depth, shape.name, nativeCompatibilityError)
	}
	wire, nativeBytecodeSnapshotError := compiled.NativeBytecodeSnapshot()
	if nativeBytecodeSnapshotError != nil {
		test.Fatalf("Go's snapshot: %v", nativeBytecodeSnapshotError)
	}
	return append(binary.LittleEndian.AppendUint64(nil, 0), wire...)
}

func runtimeDepthSameBytecode(test *testing.T, shape runtimeDepthShape, depth int, want, got []byte) {
	test.Helper()
	if len(got) < len(want) || !bytes.Equal(got[:len(want)], want) {
		at := 0
		for at < len(want) && at < len(got) && want[at] == got[at] {
			at++
		}
		test.Fatalf(
			"the %d-deep %s pattern's bytecode differs from Go's at byte %d of %d (C wrote %d)",
			depth,
			shape.name,
			at,
			len(want),
			len(got),
		)
	}
}

// Node's answer in the program's form, or its thrown error after `THROW`.
func runtimeDepthNode(test *testing.T, shape runtimeDepthShape, depth int) string {
	test.Helper()
	script := fmt.Sprintf(
		`const [head,open,middle,close,tail,flags,input]=%s;
const pattern=head+open.repeat(%d)+middle+close.repeat(%d)+tail;
try{const m=new RegExp(pattern,flags).exec(input);console.log(m===null?'null':[m.length,...Array.from(m,s=>s===undefined?'u':Buffer.from(s).toString('hex'))].join(','));}
catch(e){console.log('THROW '+e.name+': '+e.message);}`,
		jsArray(shape.head, shape.open, shape.middle, shape.close, shape.tail, shape.flags, shape.input),
		depth-1,
		depth,
	)
	output, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "node", "-e", script),
	)
	if captureError != nil || len(stderr) != 0 {
		test.Fatalf("Node: %v %s%s", captureError, output, stderr)
	}
	return string(output)
}

func jsArray(values ...string) string {
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = jsQuote(value)
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

func runtimeCompilerDepth(
	test *testing.T,
	shape runtimeDepthShape,
	binaryPath string,
	options native_runtime.Options,
	depth int,
) {
	test.Helper()
	want := runtimeDepthWant(test, shape, depth)
	node := runtimeDepthNode(test, shape, depth)
	got, runtimeDepthRunError := runtimeDepthRun(test, binaryPath, options, depth)
	if runtimeDepthRunError != nil {
		test.Fatalf("the %d-deep %s pattern: %v", depth, shape.name, runtimeDepthRunError)
	}
	runtimeDepthSameBytecode(test, shape, depth, want, got)
	match := string(got[len(want):])
	if strings.HasPrefix(node, "THROW ") {
		// The message repeats the whole pattern; its reason follows the flags.
		reason := strings.TrimSpace(node)
		if at := strings.LastIndex(reason, "/"+shape.flags+": "); at >= 0 {
			reason = reason[at+len(shape.flags)+3:]
		}
		// V8 runs out of its own stack on some deep patterns, a resource limit
		// that moves with --stack-size (J-c2vftr9): its parser says "Maximum
		// call stack size exceeded" (class from 7,000 by default) and its
		// compiler, at the first exec, "Stack overflow" (optional from 5,000).
		// Native answering at any depth is Adamic's no-limit ruling. Any other
		// refusal, a size cap among them, is a divergence and fails the row.
		if reason != "Maximum call stack size exceeded" && reason != "Stack overflow" {
			test.Fatalf(
				"Node refuses the %d-deep %s pattern that Go and native accept: %.200s",
				depth,
				shape.name,
				reason,
			)
		}
		test.Logf(
			"Node doesn't answer the %d-deep %s pattern (%s); native matched %.60s",
			depth,
			shape.name,
			reason,
			match,
		)
	} else if match != node {
		test.Fatalf("the %d-deep %s pattern's match: Node %.200q, native %.200q", depth, shape.name, node, match)
	} else {
		test.Logf("the %d-deep %s pattern matches as Node does", depth, shape.name)
	}
	test.Logf("the %d-deep %s pattern compiles to Go's %d bytes", depth, shape.name, len(want)-8)
}

// Each shape 10,000 levels deep, through the constructor in the cached
// compiler archive, on release and sanitized builds and, when ADAMIC_TEST_WASI
// opts in, on wasm32: bytecode equal to Go's, the match equal to Node's where
// Node answers. Without the opt-in the wasm32 leg isn't run and the log says
// so; nothing here skips, since a skip the census can't class reds every
// block that holds it (Judge on #landing90, Dec 1).
func TestRegExpRuntimeCompilerDepth(test *testing.T) {
	test.Parallel()
	builds := runtimeDepthBuilds
	if wasitest.Leg(test, "ADAMIC_TEST_WASI", "wasm32") {
		builds = append(slices.Clone(builds), runtimeDepthWasi)
	}
	for _, shape := range runtimeDepthShapes {
		for _, build := range builds {
			test.Run(shape.name+"/"+build.name, func(test *testing.T) {
				test.Parallel()
				binaryPath := runtimeDepthBuild(test, runtimeDepthConstructorProgram(shape), build.options)
				test.Run(strconv.Itoa(runtimeCompilerNesting), func(test *testing.T) {
					test.Parallel()
					runtimeCompilerDepth(test, shape, binaryPath, build.options, runtimeCompilerNesting)
				})
			})
		}
	}
}

// Each shape 10,000 levels deep with every pass of the compiler on a 256 KiB
// thread, so a pass that recursed once per level would overflow it on either
// build, where the constructor's main thread might hold it.
func TestRegExpRuntimeCompilerStack(test *testing.T) {
	test.Parallel()
	for _, shape := range runtimeDepthShapes {
		for _, build := range runtimeDepthBuilds {
			test.Run(shape.name+"/"+build.name, func(test *testing.T) {
				test.Parallel()
				binaryPath := runtimeDepthBuild(test, runtimeDepthStackProgram(shape), build.options)
				depth := runtimeCompilerNesting
				want := runtimeDepthWant(test, shape, depth)
				got, runtimeDepthRunError := runtimeDepthRun(test, binaryPath, build.options, depth)
				if runtimeDepthRunError != nil {
					test.Fatalf(
						"the %d-deep %s pattern compiled on a %d KiB stack: %v",
						depth,
						shape.name,
						runtimeDepthCompilerStack>>10,
						runtimeDepthRunError,
					)
				}
				runtimeDepthSameBytecode(test, shape, depth, want, got)
				if len(got) != len(want) {
					test.Fatalf(
						"the %d-deep %s pattern wrote %d bytes past its program",
						depth,
						shape.name,
						len(got)-len(want),
					)
				}
				test.Logf(
					"the %d-deep %s pattern compiles in %d KiB of stack to Go's bytecode",
					depth,
					shape.name,
					runtimeDepthCompilerStack>>10,
				)
			})
		}
	}
}
