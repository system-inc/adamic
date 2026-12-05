// Package generate streams clang's Objective-C JSON AST into checked bindings.
package generate

import (
	"encoding/json"
	"fmt"
	"io"
)

type writtenType struct {
	Qual      string `json:"qualType"`
	Desugared string `json:"desugaredQualType"`
}
type reference struct {
	Name string `json:"name"`
}
type location struct {
	File           string
	Offset, Length int
	Valid          bool
}
type node struct {
	Kind, Name, Value, Tag                                          string
	Location, Begin, End                                            location
	Type, Result, Underlying                                        writtenType
	Super, Interface, Getter, Setter                                reference
	Instance, Implicit, Variadic, Readonly, ClassProperty, Complete bool
	Children                                                        []*node
	Framework                                                       string
	// KeepNeedlessWords is the generator's, not clang's: a method whose shortened name would
	// collide with a sibling's keeps its full one (see emitClass).
	KeepNeedlessWords bool
	// SetterOnly is the generator's too: a property's setter offered as a method, since its
	// getter's result can't cross (see emitClass).
	SetterOnly bool
	// Unowned is a property whose value the object doesn't hold: weak, assign or unsafe_unretained
	// (NSView's window, its superview). Leaves read it (generator_leaves.go).
	Unowned bool
}
type astStream struct {
	decoder *json.Decoder
	file    string
}

// readAst consumes the translation unit's inner array individually. No raw JSON
// translation unit or complete syntax tree is retained. Even discarded nodes
// are walked because their locations affect the next declaration's file delta.
func readAst(input io.Reader, visit func(*node) error) error {
	stream := &astStream{decoder: json.NewDecoder(input)}
	if expectError := stream.expect('{'); expectError != nil {
		return expectError
	}
	kind := ""
	for stream.decoder.More() {
		token, tokenError := stream.decoder.Token()
		if tokenError != nil {
			return tokenError
		}
		key, isKey := token.(string)
		if !isKey {
			// Invariant: inside an object, json.Decoder hands back each key as a string before its value.
			panic(fmt.Sprintf("JSON object key is %T", token))
		}
		switch key {
		case "loc":
			if _, readLocationError := stream.readLocation(); readLocationError != nil {
				return readLocationError
			}
		case "range":
			if _, _, readRangeError := stream.readRange(); readRangeError != nil {
				return readRangeError
			}
		case "kind":
			if decodeError := stream.decoder.Decode(&kind); decodeError != nil {
				return decodeError
			}
		case "inner":
			if kind != "TranslationUnitDecl" {
				return fmt.Errorf("expected TranslationUnitDecl, got %q", kind)
			}
			if expectError := stream.expect('['); expectError != nil {
				return expectError
			}
			for stream.decoder.More() {
				node, readNodeError := stream.readNode()
				if readNodeError != nil {
					return readNodeError
				}
				if visitError := visit(node); visitError != nil {
					return visitError
				}
			}
			if expectError := stream.expect(']'); expectError != nil {
				return expectError
			}
		default:
			if discardError := stream.discard(); discardError != nil {
				return discardError
			}
		}
	}
	if expectError := stream.expect('}'); expectError != nil {
		return expectError
	}
	if kind != "TranslationUnitDecl" {
		return fmt.Errorf("expected translation unit")
	}
	if trailing, tokenError := stream.decoder.Token(); tokenError != io.EOF {
		if tokenError != nil {
			return fmt.Errorf("trailing JSON: %w", tokenError)
		}
		return fmt.Errorf("trailing JSON: %v", trailing)
	}
	return nil
}
func (stream *astStream) expect(want rune) error {
	token, tokenError := stream.decoder.Token()
	if tokenError != nil {
		return tokenError
	}
	if token != json.Delim(want) {
		return fmt.Errorf("JSON: expected %c, got %v", want, token)
	}
	return nil
}
func (stream *astStream) discard() error {
	token, tokenError := stream.decoder.Token()
	if tokenError != nil {
		return tokenError
	}
	if delimiter, ok := token.(json.Delim); ok {
		for stream.decoder.More() {
			if delimiter == '{' {
				key, tokenError := stream.decoder.Token()
				if tokenError != nil {
					return tokenError
				}
				if key == "loc" {
					if _, readLocationError := stream.readLocation(); readLocationError != nil {
						return readLocationError
					}
					continue
				}
				if key == "range" {
					if _, _, readRangeError := stream.readRange(); readRangeError != nil {
						return readRangeError
					}
					continue
				}
			}
			if discardError := stream.discard(); discardError != nil {
				return discardError
			}
		}
		_, tokenError = stream.decoder.Token()
	}
	return tokenError
}
func (stream *astStream) readLocation() (location, error) {
	result := location{File: stream.file}
	if expectError := stream.expect('{'); expectError != nil {
		return result, expectError
	}
	for stream.decoder.More() {
		token, tokenError := stream.decoder.Token()
		if tokenError != nil {
			return result, tokenError
		}
		key, isKey := token.(string)
		if !isKey {
			// Invariant: inside an object, json.Decoder hands back each key as a string before its value.
			panic(fmt.Sprintf("JSON object key is %T", token))
		}
		switch key {
		case "file":
			if decodeError := stream.decoder.Decode(&stream.file); decodeError != nil {
				return result, decodeError
			}
			result.File = stream.file
		case "offset":
			if decodeError := stream.decoder.Decode(&result.Offset); decodeError != nil {
				return result, decodeError
			}
			result.Valid = true
		case "tokLen":
			if decodeError := stream.decoder.Decode(&result.Length); decodeError != nil {
				return result, decodeError
			}
		case "spellingLoc":
			if _, readLocationError := stream.readLocation(); readLocationError != nil {
				return result, readLocationError
			}
		case "expansionLoc":
			expansion, readLocationError := stream.readLocation()
			if readLocationError != nil {
				return result, readLocationError
			}
			result = expansion
		// includedFrom is the including file, not the location's own file. It
		// neither consumes nor supplies clang's source-location filename delta.
		default:
			if discardError := stream.discard(); discardError != nil {
				return result, discardError
			}
		}
	}
	return result, stream.expect('}')
}

// readRange reads a range's begin and end, each the zero location when the range names none.
func (stream *astStream) readRange() (location, location, error) {
	var begin location
	var end location
	if expectError := stream.expect('{'); expectError != nil {
		return begin, end, expectError
	}
	for stream.decoder.More() {
		token, fieldError := stream.decoder.Token()
		if fieldError != nil {
			return begin, end, fieldError
		}
		key, isKey := token.(string)
		if !isKey {
			// Invariant: inside an object, json.Decoder hands back each key as a string before its value.
			panic(fmt.Sprintf("JSON object key is %T", token))
		}
		switch key {
		case "begin":
			begin, fieldError = stream.readLocation()
		case "end":
			end, fieldError = stream.readLocation()
		default:
			fieldError = stream.discard()
		}
		if fieldError != nil {
			return begin, end, fieldError
		}
	}
	return begin, end, stream.expect('}')
}
func (stream *astStream) readNode() (*node, error) {
	parsed := &node{}
	if expectError := stream.expect('{'); expectError != nil {
		return nil, expectError
	}
	for stream.decoder.More() {
		token, fieldError := stream.decoder.Token()
		if fieldError != nil {
			return nil, fieldError
		}
		key, isKey := token.(string)
		if !isKey {
			// Invariant: inside an object, json.Decoder hands back each key as a string before its value.
			panic(fmt.Sprintf("JSON object key is %T", token))
		}
		switch key {
		case "kind":
			fieldError = stream.decoder.Decode(&parsed.Kind)
		case "name":
			fieldError = stream.decoder.Decode(&parsed.Name)
		case "value":
			var value json.Token
			value, fieldError = stream.decoder.Token()
			if fieldError == nil {
				switch typed := value.(type) {
				case string:
					parsed.Value = typed
				case bool:
					parsed.Value = fmt.Sprint(typed)
				case float64:
					parsed.Value = fmt.Sprint(typed)
				default:
					fieldError = fmt.Errorf("unexpected AST value %v", value)
				}
			}
		case "tagUsed":
			fieldError = stream.decoder.Decode(&parsed.Tag)
		case "type":
			fieldError = stream.decoder.Decode(&parsed.Type)
		case "returnType":
			fieldError = stream.decoder.Decode(&parsed.Result)
		case "fixedUnderlyingType":
			fieldError = stream.decoder.Decode(&parsed.Underlying)
		case "super":
			fieldError = stream.decoder.Decode(&parsed.Super)
		case "interface":
			fieldError = stream.decoder.Decode(&parsed.Interface)
		case "getter":
			fieldError = stream.decoder.Decode(&parsed.Getter)
		case "setter":
			fieldError = stream.decoder.Decode(&parsed.Setter)
		case "instance":
			fieldError = stream.decoder.Decode(&parsed.Instance)
		case "isImplicit":
			fieldError = stream.decoder.Decode(&parsed.Implicit)
		case "variadic":
			fieldError = stream.decoder.Decode(&parsed.Variadic)
		case "readonly":
			fieldError = stream.decoder.Decode(&parsed.Readonly)
		case "weak", "assign", "unsafe_unretained":
			var set bool
			fieldError = stream.decoder.Decode(&set)
			parsed.Unowned = parsed.Unowned || set
		case "class":
			fieldError = stream.decoder.Decode(&parsed.ClassProperty)
		case "completeDefinition":
			fieldError = stream.decoder.Decode(&parsed.Complete)
		case "loc":
			parsed.Location, fieldError = stream.readLocation()
		case "range":
			parsed.Begin, parsed.End, fieldError = stream.readRange()
		case "inner":
			if fieldError = stream.expect('['); fieldError == nil {
				for stream.decoder.More() {
					var child *node
					child, fieldError = stream.readNode()
					if fieldError != nil {
						break
					}
					if keepChildren(parsed.Kind) {
						parsed.Children = append(parsed.Children, child)
					}
				}
				if fieldError == nil {
					fieldError = stream.expect(']')
				}
			}
		default:
			fieldError = stream.discard()
		}
		if fieldError != nil {
			return nil, fieldError
		}
	}
	if expectError := stream.expect('}'); expectError != nil {
		return nil, expectError
	}
	return parsed, nil
}

// Keep only declaration facts and evaluated enum expressions. Function bodies,
// typedef type trees and arbitrary expressions are visited then discarded.
func keepChildren(kind string) bool {
	switch kind {
	case "ObjCInterfaceDecl", "ObjCProtocolDecl", "ObjCCategoryDecl", "ObjCMethodDecl", "ObjCPropertyDecl",
		"ParmVarDecl", "FunctionDecl", "EnumDecl", "EnumConstantDecl", "RecordDecl", "TypedefDecl", "FieldDecl",
		"ConstantExpr", "ImplicitCastExpr":
		return true
	}
	return false
}
