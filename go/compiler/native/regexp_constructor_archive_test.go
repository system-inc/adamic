package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

const constructorPreamble = `#define ADAMIC_REGEXP_RUNTIME_COMPILER 1
#include "adamic.h"
#include <stdio.h>
#include <string.h>
static adamic_string *text(const char *bytes,size_t length) {
 adamic_string *value=adamic_string_allocate(length);memcpy((char *)value->bytes,bytes,length);return value;
}
static void show(adamic_string *value) {
 if(value==NULL){puts("undefined");return;}
 for(size_t i=0;i<value->length;i++)printf("%02x",(unsigned char)value->bytes[i]);puts("");
}
static void item(adamic_array *array,size_t i) {show(array==NULL?NULL:array->elements[i].reference);}
`

// Expected output is produced by live Node from the same counted patterns.
// Native and wasm exercise the public constructor, not the parser test seam.
func constructorArchiveNode(test *testing.T, options native_runtime.Options, family string) {
	test.Helper()
	var builder strings.Builder
	var js strings.Builder
	if family == "splitSource" {
		// Split linking needs a cross-unit call, independently of the larger
		// ownership witness. Its arguments are counted and released by make.
		builder.WriteString(`#define ADAMIC_REGEXP_RUNTIME_COMPILER 1
#include "adamic.h"
#include <stdio.h>
#include <string.h>
static adamic_object *make(void) {
 adamic_string *p=adamic_string_allocate(3),*f=adamic_string_allocate(2);
 memcpy((char *)p->bytes,"a/b",3);memcpy((char *)f->bytes,"ig",2);
 adamic_object *r=adamic_regex_compile_new(p,f);adamic_release(p);adamic_release(f);return r;
}
`)
	} else {
		builder.WriteString(constructorPreamble)
	}
	builder.WriteString("int main(int argc,char **argv){adamic_start(argc,argv);\n")
	js.WriteString(`const show=s=>console.log(s===undefined?'undefined':Buffer.from(s).toString('hex'));`)
	switch family {
	case "splitSource":
		builder.WriteString(`adamic_object *r=make();if(r==NULL)adamic_uncaught();
 adamic_string *source=r->slots[2].reference,*flags=r->slots[3].reference;
 fwrite(source->bytes,1,source->length,stdout);puts("");fwrite(flags->bytes,1,flags->length,stdout);puts("");adamic_release(r);
`)
		js.WriteString(`{const r=new RegExp('a/b','ig');console.log(r.source);console.log(r.flags);}`)
	case "source", "flags":
		for index, row := range [][2]string{
			{"", ""},
			{"a/b\n\r\u2028\u2029", "mi"},
			{"[/]", "u"},
			{"a\x00b", "u"},
			{"(?<x>a)", "ysumigd"},
			{"[\\q{ab}]", "v"},
		} {
			if (family == "source" && index >= 4) || (family == "flags" && index < 4) {
				continue
			}
			fmt.Fprintf(
				&builder,
				"{adamic_string *p=text(%s,%d),*f=text(%s,%d);adamic_object *r=adamic_regex_compile_new(p,f);adamic_release(p);adamic_release(f);if(r==NULL)adamic_uncaught();show(r->slots[2].reference);show(r->slots[3].reference);adamic_release(r);}\n",
				cString(row[0]),
				len(row[0]),
				cString(row[1]),
				len(row[1]),
			)
			fmt.Fprintf(
				&js,
				"{const r=new RegExp(%s,%s);show(r.source);show(r.flags);}",
				jsQuote(row[0]),
				jsQuote(row[1]),
			)
		}
		builder.WriteString(
			"{adamic_object *r=adamic_regex_compile_new(NULL,NULL);show(r->slots[2].reference);show(r->slots[3].reference);adamic_release(r);}\n",
		)
		js.WriteString("{const r=new RegExp(undefined,undefined);show(r.source);show(r.flags);}")
	case "syntaxErrors", "syntaxBracket", "syntaxEscape", "syntaxGroup", "flagErrors":
		for index, row := range [][2]string{{"[", "u"}, {"\\", ""}, {"(?<x>", "u"}, {"a", "gg"}, {"a", "uv"}} {
			if (strings.HasPrefix(family, "syntax") && index >= 3) || (family == "flagErrors" && index < 3) {
				continue
			}
			// Each wasm error witness is a separate Loom unit, including its build.
			if (family == "syntaxBracket" && index != 0) ||
				(family == "syntaxEscape" && index != 1) ||
				(family == "syntaxGroup" && index != 2) {
				continue
			}
			fmt.Fprintf(
				&builder,
				"{adamic_string *p=text(%s,%d),*f=text(%s,%d);adamic_object *r=adamic_regex_compile_new(p,f);adamic_release(p);adamic_release(f);if(r!=NULL){puts(\"accepted\");adamic_release(r);}else{show(adamic_thrown->slots[0].reference);show(adamic_thrown->slots[1].reference);adamic_release(adamic_thrown);adamic_thrown=NULL;}}\n",
				cString(row[0]),
				len(row[0]),
				cString(row[1]),
				len(row[1]),
			)
			fmt.Fprintf(
				&js,
				"try{new RegExp(%s,%s);console.log('accepted');}catch(e){show(e.name);show(e.message);}",
				jsQuote(row[0]),
				jsQuote(row[1]),
			)
		}
	case "ownership":
		builder.WriteString(`{
 adamic_string *p=text("(?<x>a)",7),*f=text("gdu",3),*input=text("aba",3);
 adamic_object *r=adamic_regex_compile_new(p,f);adamic_release(p);adamic_release(f);if(r==NULL)adamic_uncaught();
 r->slots[1].number=2;
 adamic_object *iterator=adamic_regex_match_all(input,r);adamic_release(r);
 adamic_array *m=adamic_regex_iterator_step(iterator);
 item(m,0);adamic_object *groups=adamic_retain(m->properties->slots[2].reference);
 adamic_array *indices=m->properties->slots[3].reference;
 adamic_object *index_groups=adamic_retain(indices->properties->slots[2].reference);
 adamic_release(m);adamic_release(iterator);
 show(adamic_regex_group_lookup(groups,"x",false));puts(adamic_regex_group_lookup(groups,"#compiler",false)==NULL?"undefined":"visible");
 adamic_object *pair=adamic_regex_group_lookup(index_groups,"x",false);
 printf("%.0f %.0f\n",pair->slots[0].number,pair->slots[1].number);
 adamic_release(groups);adamic_release(index_groups);
 p=text("(a)",3);f=text("u",1);r=adamic_regex_compile_new(p,f);adamic_release(p);adamic_release(f);
 adamic_array *pieces=adamic_regex_split(input,r,4294967295);adamic_release(r);
 for(size_t i=0;i<pieces->length;i++)item(pieces,i);adamic_release(pieces);adamic_release(input);
 }
`)
		js.WriteString(
			`{const r=new RegExp('(?<x>a)','gdu');r.lastIndex=2;const iterator='aba'.matchAll(r);const m=iterator.next().value;show(m[0]);show(m.groups.x);show(m.groups['#compiler']);console.log(m.indices.groups.x.join(' '));for(const s of 'aba'.split(new RegExp('(a)','u')))show(s);}`,
		)
	default:
		test.Fatal("unknown family")
	}
	builder.WriteString("return 0;}\n")
	want, nodeError, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "node", "-e", js.String()),
	)
	if captureError != nil || len(nodeError) != 0 {
		test.Fatalf("Node: %v %s%s", captureError, want, nodeError)
	}
	if directory := os.Getenv("ADAMIC_REGEX_CONSTRUCTOR_ARTIFACTS"); directory != "" {
		if writeError := os.WriteFile(
			filepath.Join(directory, family+".c"),
			[]byte(builder.String()),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		if writeError := os.WriteFile(filepath.Join(directory, family+".node"), want, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	binary := filepath.Join(test.TempDir(), "constructor")
	if buildError := Build(builder.String(), binary, options); buildError != nil {
		test.Fatal(buildError)
	}
	command := exec.CommandContext(test.Context(), binary)
	if options.Target == "wasm32-wasi" {
		command = exec.CommandContext(
			test.Context(),
			"node",
			"--disable-warning=ExperimentalWarning",
			"../../tests/oracle/node/wasi.mjs",
			binary,
		)
	}
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1")
	got, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if captureError != nil {
		test.Fatalf("constructor: %v %s%s", captureError, got, stderr)
	}
	if !bytes.Equal(want, got) || len(stderr) != 0 {
		test.Fatalf("Node disagreement (%s):\nNode: %s\nnative: %s%s", family, want, got, stderr)
	}
}

// A JSON string is also a JavaScript string literal. NUL stays length-delimited.
func jsQuote(value string) string { return fmt.Sprintf("%q", value) }

func TestRegExpConstructorSourceArchive(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Sanitize: true}, "source")
}
func TestRegExpConstructorSourceArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "source")
}
func TestRegExpConstructorSyntaxErrorsArchive(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Sanitize: true}, "syntaxErrors")
}
func TestRegExpConstructorSyntaxBracketArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "syntaxBracket")
}
func TestRegExpConstructorSyntaxEscapeArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "syntaxEscape")
}
func TestRegExpConstructorSyntaxGroupArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "syntaxGroup")
}
func TestRegExpConstructorOwnershipArchive(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Sanitize: true}, "ownership")
}
func TestRegExpConstructorOwnershipArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "ownership")
}
func TestRegExpConstructorSplitSourceArchive(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Split: true, Jobs: 2, Sanitize: true}, "splitSource")
}
func TestRegExpConstructorSplitSourceArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "splitSource")
}

func TestRegExpConstructorFlagsArchive(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Sanitize: true}, "flags")
}

func compilerArchiveCache(test *testing.T, options native_runtime.Options) {
	test.Helper()
	source := "#define ADAMIC_REGEXP_RUNTIME_COMPILER 1\n"
	library, regexpCompilerLibraryError := regexpCompilerLibrary(source, options)
	if regexpCompilerLibraryError != nil {
		test.Fatal(regexpCompilerLibraryError)
	}
	reused, regexpCompilerLibraryError := regexpCompilerLibrary(source, options)
	if regexpCompilerLibraryError != nil || reused != library {
		test.Fatalf("archive reuse: %s %s %v", library, reused, regexpCompilerLibraryError)
	}
	compiler, pathError := toolchain.Path(native_runtime.CompilerName(options))
	if pathError != nil {
		test.Fatal(pathError)
	}
	output, combinedOutputError := toolchain.Command(
		native_runtime.ArchiverName(compiler),
		"t",
		library,
	).CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("archive members: %v %s", combinedOutputError, output)
	}
	members := strings.Fields(string(output))
	if len(members) != 7 {
		test.Fatalf("compiler archive: %v", members)
	}
	for _, member := range members {
		if !strings.HasPrefix(member, "regexp_compile_") {
			test.Fatalf("ordinary unit entered compiler archive: %s", member)
		}
	}
	test.Log("compiler cache reuses seven compiler-only units")
}

func TestRegExpConstructorUsesOrdinaryRuntime(test *testing.T) {
	test.Parallel()
	source := "#define ADAMIC_REGEXP_RUNTIME_COMPILER 1\n"
	ordinary, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
		"",
		source,
		native_runtime.Options{Sanitize: true},
	)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	plain, runtimeLibraryError := native_runtime.RuntimeLibrary("", native_runtime.Options{Sanitize: true})
	if runtimeLibraryError != nil || ordinary != plain {
		test.Fatalf("construction needs a second ordinary runtime: %s %s %v", ordinary, plain, runtimeLibraryError)
	}
	test.Log("construction shares the ordinary runtime")
}

func TestRegExpConstructorFlagsArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "flags")
}

func TestRegExpCompilerArchiveCache(test *testing.T) {
	test.Parallel()
	compilerArchiveCache(test, native_runtime.Options{Sanitize: true})
}
func TestRegExpCompilerArchiveCacheWasm(test *testing.T) {
	test.Parallel()
	compilerArchiveCache(test, native_runtime.Options{Target: "wasm32-wasi"})
}
func TestRegExpConstructorFlagErrorsArchive(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Sanitize: true}, "flagErrors")
}
func TestRegExpConstructorFlagErrorsArchiveWasm(test *testing.T) {
	test.Parallel()
	constructorArchiveNode(test, native_runtime.Options{Target: "wasm32-wasi"}, "flagErrors")
}
