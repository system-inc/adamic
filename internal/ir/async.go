package ir

import "reflect"

// GeneratedType has an unexported provenance identity. Source names, fields and brands cannot
// construct it. Only these canonical protocol identities are accepted by the cycle finder.
type runtimeIdentity struct{ kind int }

var asyncFrameIdentity = &runtimeIdentity{1}
var asyncPromiseIdentity = &runtimeIdentity{2}
var asyncReactionIdentity = &runtimeIdentity{3}

func AsyncGeneratedTypes() []*GeneratedType {
	return []*GeneratedType{
		{"adamic_generated_frame_0", asyncFrameIdentity},
		{"adamic_async_promise", asyncPromiseIdentity},
		{"adamic_async_reaction", asyncReactionIdentity},
	}
}

// Promise expressions and loop-backed host operations can occur without a Promise local or return signature,
// for example under typeof. Walk the ordinary IR operands, not checker metadata.
func containsPromise(value reflect.Value) bool {
	if !value.IsValid() {
		return false
	}
	if value.CanInterface() {
		if call, ok := value.Interface().(NodeFSFile); ok && call.RetainsListener() {
			return true
		}
		if expression, ok := value.Interface().(Expression); ok && expression.Type() == Promise {
			return true
		}
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		return !value.IsNil() && containsPromise(value.Elem())
	case reflect.Struct:
		if value.Type().PkgPath() != reflect.TypeFor[PromiseValue]().PkgPath() {
			return false
		}
		for index := 0; index < value.NumField(); index++ {
			if containsPromise(value.Field(index)) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			if containsPromise(value.Index(index)) {
				return true
			}
		}
	}
	return false
}
