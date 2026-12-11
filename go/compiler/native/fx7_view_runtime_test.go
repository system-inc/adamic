package native

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Runtime controls bypass the language's prohibition on owning reference cycles.
func TestFx7ViewCycleAndStackGuard(test *testing.T) {
	test.Parallel()
	source := `
#include "view_unions_untagged.h"
#include <stdint.h>
int main(int argc, char **argv) {
 (void)argv;
 static const char *const names[]={"next"}; static const bool references[]={true};
 static const adamic_field_kind kinds[]={adamic_field_reference};
 static const adamic_shape shape={1,names,references,NULL,kinds};
 adamic_object *object=adamic_object_new(&shape);
 object->slots[0].reference=object;
 adamic_object_field_types(object)[0]=adamic_rep_object;
 const adamic_view_untagged_field fields[]={{"next",2,false}};
 const size_t members[]={1,3};
 const adamic_view_untagged_contract contracts[]={
 {.kind=2,.of=adamic_rep_object,.fields=fields,.field_count=1},
 {.kind=4,.of=adamic_rep_object,.members=members,.member_count=2},
 {.kind=7,.of=adamic_rep_undefined}};
 if(argc>2) {
  object->slots[0].reference=NULL;
  adamic_object_field_types(object)[0]=adamic_rep_undefined;
  for(size_t i=0;i<2000;i++) {
   adamic_object *next=adamic_object_new(&shape);
   next->slots[0].reference=object;
   adamic_object_field_types(next)[0]=adamic_rep_object;
   object=next;
  }
 }
 adamic_view_union_value value=adamic_view_union_heap((const adamic_heap *)object);
 if(argc==2) adamic_stack_limit=UINTPTR_MAX;
 bool matches=adamic_view_untagged_plain_matches(contracts,3,1,&value);
 if(argc>2) {
  while(object!=NULL) {
   adamic_object *next=object->slots[0].reference;
   object->slots[0].reference=NULL;
   adamic_release(object);
   object=next;
  }
 } else {
  object->slots[0].reference=NULL;
  adamic_release(object);
 }
 return matches ? 0 : 1;
}
`
	for _, sanitized := range []bool{false, true} {
		binary := filepath.Join(test.TempDir(), "view-runtime")
		if buildError := Build(source, binary, native_runtime.Options{Sanitize: sanitized}); buildError != nil {
			test.Fatal(buildError)
		}
		for _, mode := range []string{"cycle", "guard", "deep"} {
			guard := mode == "guard"
			arguments := []string{}
			if guard {
				arguments = append(arguments, "guard")
			}
			command := exec.CommandContext(test.Context(), binary, arguments...)
			if mode == "deep" {
				command = exec.CommandContext(
					test.Context(),
					"sh",
					"-c",
					"ulimit -s 512; exec \"$1\" deep walk",
					"fx7",
					binary,
				)
			}
			var out bytes.Buffer
			var errout bytes.Buffer
			runError := child_guard.CaptureTo(test_deadline.Context(test), command, &out, &errout)
			if guard {
				failure, ok := runError.(*exec.ExitError)
				if !ok ||
					failure.ExitCode() != 70 ||
					errout.String() != "adamic: panic: RangeError: Maximum call stack size exceeded\n" {
					test.Fatalf("guard: %v %q", runError, errout.String())
				}
			} else if runError != nil || errout.Len() != 0 {
				test.Fatalf("%s: %v %q", mode, runError, errout.String())
			}
		}
	}
}

// A tuple must keep its object kind until all contract matching has finished.
func TestFx7TupleSelectionBeforeDiagnosticKindRelease(test *testing.T) {
	test.Parallel()
	fx7TupleSelectionBeforeDiagnosticKind(test, false)
}

func TestFx7TupleSelectionBeforeDiagnosticKindSanitized(test *testing.T) {
	test.Parallel()
	fx7TupleSelectionBeforeDiagnosticKind(test, true)
}

func fx7TupleSelectionBeforeDiagnosticKind(test *testing.T, sanitized bool) {
	test.Helper()
	source := `
#include "view_unions_untagged.h"
int main(void) {
 static const adamic_shape shape={0,NULL,NULL,NULL,NULL};
 adamic_object *object=adamic_object_new(&shape);
 object->tuple=true;
 const adamic_view_untagged_contract contracts[]={
 {.kind=2,.of=adamic_rep_object,.fixed_tuple=true,.tuple_count=0}};
 size_t selected=adamic_view_untagged_plain_select(object,contracts,1,1,"view.value","readonly []");
 adamic_release(object);
 return selected==1 ? 0 : 1;
}
`
	binary := filepath.Join(test.TempDir(), "tuple-selection")
	if buildError := Build(source, binary, native_runtime.Options{Sanitize: sanitized}); buildError != nil {
		test.Fatal(buildError)
	}
	output, combinedOutputError := exec.Command(binary).CombinedOutput()
	if combinedOutputError != nil || len(output) != 0 {
		test.Fatalf("sanitized=%v: %v %s", sanitized, combinedOutputError, output)
	}
}
