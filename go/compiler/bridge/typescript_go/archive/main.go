// Build with go build -buildmode=c-archive -o /path/tsgo.a ./go/compiler/bridge/typescript_go/archive.
package main

/*
#include "tsgo.h"
#include <stdlib.h>
#include <string.h>
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"

	// The header this package's tsgo.h includes is that package's embedded file. Go hashes only the files in this
	// folder for a cgo build, so without the import an edit to the header would get the old compile from its cache.
	_ "github.com/system-inc/adamic/go/compiler/bridge/typescript_go"
	bridge "github.com/system-inc/adamic/go/compiler/bridge/typescript_go/checker"
)

var programs = struct {
	sync.Mutex
	next uint64
	live map[uint64]*bridge.Program
}{live: make(map[uint64]*bridge.Program)}

func text(view C.tsgo_view) string { return C.GoStringN(view.data, C.int(view.length)) }
func buffer(value string) C.tsgo_buffer {
	if len(value) == 0 {
		return C.tsgo_buffer{}
	}
	data := C.malloc(C.size_t(len(value)))
	if data == nil {
		// Invariant: cgo's C.malloc never returns nil, since it ends the program itself when memory runs out.
		panic("out of memory allocating bridge output")
	}
	// Unsafe: value isn't empty, so its bytes are there, and memcpy reads that many of them and keeps no pointer.
	C.memcpy(data, unsafe.Pointer(unsafe.StringData(value)), C.size_t(len(value)))
	// Unsafe: data is C's own allocation of that length, with no Go memory in it, for the bridge's caller to free.
	return C.tsgo_buffer{data: (*C.char)(data), length: C.size_t(len(value))}
}

// failed says value as the call's error and answers status, for the caller to return.
//
// Mutates: error is the C caller's out parameter, where every call that fails in Go leaves its message.
func failed(error *C.tsgo_buffer, status int, value any) C.int {
	*error = buffer(fmt.Sprint(value))
	return C.int(status)
}

// recoverFailure turns a panic of the exported function that defers it into a failed call, since none may cross into C.
//
// Mutates: status is the deferring function's named result, which only a deferred recover can set after a panic.
func recoverFailure(status *C.int, error *C.tsgo_buffer) {
	if value := recover(); value != nil {
		*status = failed(error, C.TSGO_CHECKER, value)
	}
}

// tsgo_go_create opens a program and answers its handle.
//
// Mutates: handle is the C caller's out parameter, set once the program is open.
//
//export tsgo_go_create
func tsgo_go_create(
	configuration C.tsgo_view,
	files *C.tsgo_view,
	count C.size_t,
	handle *C.tsgo_handle,
	error *C.tsgo_buffer,
) (status C.int) {
	defer recoverFailure(&status, error)
	programs.Lock()
	defer programs.Unlock()
	roots := make([]string, int(count))
	// Unsafe: boundary.c, the one caller, hands count views it allocated and filled, and frees them after this returns.
	for index, file := range unsafe.Slice(files, int(count)) {
		roots[index] = text(file)
	}
	program, openError := bridge.Open(text(configuration), roots)
	if openError != nil {
		return failed(error, C.TSGO_CHECKER, openError)
	}
	// Adamic numbers represent these IDs exactly; refuse rather than wrap or round.
	if programs.next == (1<<53)-1 {
		return failed(error, C.TSGO_HANDLE, "handle space exhausted")
	}
	if profileError := startProfile(); profileError != nil {
		return failed(error, C.TSGO_CHECKER, profileError)
	}
	programs.next++
	programs.live[programs.next] = program
	*handle = C.tsgo_handle(programs.next)
	return C.TSGO_OK
}

// tsgo_go_query answers what the checker says at a position of a file.
//
// Mutates: result is the C caller's out parameter, filled once the query has answered.
//
//export tsgo_go_query
func tsgo_go_query(
	handle C.tsgo_handle,
	file C.tsgo_view,
	position C.uint64_t,
	result *C.tsgo_result,
	error *C.tsgo_buffer,
) (status C.int) {
	defer recoverFailure(&status, error)
	programs.Lock()
	defer programs.Unlock()
	program := programs.live[uint64(handle)]
	if program == nil {
		return failed(error, C.TSGO_HANDLE, "invalid or released checker handle")
	}
	answer, queryError := program.Query(text(file), uint64(position))
	if queryError != nil {
		return failed(error, C.TSGO_CHECKER, queryError)
	}
	result.kind = C.uint32_t(answer.Kind)
	result.symbol = buffer(answer.Symbol)
	result._type = buffer(answer.Type)
	return C.TSGO_OK
}

// tsgo_go_type_parts answers the parts of the type at a range of a file.
//
// Mutates: parts is the C caller's out parameter, set once the checker has answered.
//
//export tsgo_go_type_parts
func tsgo_go_type_parts(
	handle C.tsgo_handle,
	file C.tsgo_view,
	start, end C.uint64_t,
	kind C.tsgo_view,
	parts, error *C.tsgo_buffer,
) (status C.int) {
	defer recoverFailure(&status, error)
	programs.Lock()
	defer programs.Unlock()
	started := queryStarted()
	defer queryFinished(started, true)
	program := programs.live[uint64(handle)]
	if program == nil {
		return failed(error, C.TSGO_HANDLE, "invalid or released checker handle")
	}
	answer, typePartsError := program.TypeParts(text(file), uint64(start), uint64(end), text(kind))
	if typePartsError != nil {
		return failed(error, C.TSGO_CHECKER, typePartsError)
	}
	*parts = buffer(answer)
	return C.TSGO_OK
}

// tsgo_go_inspect answers one question about the node at a range of a file.
//
// Mutates: facts is the C caller's out parameter, set once the checker has answered.
//
//export tsgo_go_inspect
func tsgo_go_inspect(
	handle C.tsgo_handle,
	file C.tsgo_view,
	start, end C.uint64_t,
	kind, question C.tsgo_view,
	facts, error *C.tsgo_buffer,
) (status C.int) {
	defer recoverFailure(&status, error)
	programs.Lock()
	defer programs.Unlock()
	started := queryStarted()
	defer queryFinished(started, false)
	program := programs.live[uint64(handle)]
	if program == nil {
		return failed(error, C.TSGO_HANDLE, "invalid or released checker handle")
	}
	answer, inspectError := program.Inspect(text(file), uint64(start), uint64(end), text(kind), text(question))
	if inspectError != nil {
		return failed(error, C.TSGO_CHECKER, inspectError)
	}
	*facts = buffer(answer)
	return C.TSGO_OK
}

//export tsgo_go_release
func tsgo_go_release(handle C.tsgo_handle, error *C.tsgo_buffer) (status C.int) {
	defer recoverFailure(&status, error)
	programs.Lock()
	defer programs.Unlock()
	if programs.live[uint64(handle)] == nil {
		return failed(error, C.TSGO_HANDLE, "invalid or released checker handle")
	}
	delete(programs.live, uint64(handle))
	if len(programs.live) == 0 {
		stopProfile()
	}
	return C.TSGO_OK
}

func main() {
	// A c-archive needs a main package, and its main never runs: C calls the exported functions.
}
