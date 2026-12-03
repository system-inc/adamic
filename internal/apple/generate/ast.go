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
	// (NSView's window, its superview). Leaves read it (leaves.go).
	Unowned bool
}
type astStream struct {
	decoder *json.Decoder
	file    string
}

// readAST consumes the translation unit's inner array individually. No raw JSON
// translation unit or complete syntax tree is retained. Even discarded nodes
// are walked because their locations affect the next declaration's file delta.
func readAST(input io.Reader, visit func(*node) error) error {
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
		key := token.(string)
		switch key {
		case "loc":
			if _, readLocationError := stream.readLocation(); readLocationError != nil {
				return readLocationError
			}
		case "range":
			if readRangeError := stream.readRange(&node{}); readRangeError != nil {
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
	if _, tokenError := stream.decoder.Token(); tokenError != io.EOF {
		return fmt.Errorf("trailing JSON: %v", tokenError)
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
					if readRangeError := stream.readRange(&node{}); readRangeError != nil {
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
		switch token.(string) {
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
func (stream *astStream) readRange(node *node) error {
	if expectError := stream.expect('{'); expectError != nil {
		return expectError
	}
	for stream.decoder.More() {
		token, err := stream.decoder.Token()
		if err != nil {
			return err
		}
		switch token.(string) {
		case "begin":
			node.Begin, err = stream.readLocation()
		case "end":
			node.End, err = stream.readLocation()
		default:
			err = stream.discard()
		}
		if err != nil {
			return err
		}
	}
	return stream.expect('}')
}
func (stream *astStream) readNode() (*node, error) {
	n := &node{}
	if expectError := stream.expect('{'); expectError != nil {
		return nil, expectError
	}
	for stream.decoder.More() {
		token, err := stream.decoder.Token()
		if err != nil {
			return nil, err
		}
		switch token.(string) {
		case "kind":
			err = stream.decoder.Decode(&n.Kind)
		case "name":
			err = stream.decoder.Decode(&n.Name)
		case "value":
			var value json.Token
			value, err = stream.decoder.Token()
			if err == nil {
				switch typed := value.(type) {
				case string:
					n.Value = typed
				case bool:
					n.Value = fmt.Sprint(typed)
				case float64:
					n.Value = fmt.Sprint(typed)
				default:
					err = fmt.Errorf("unexpected AST value %v", value)
				}
			}
		case "tagUsed":
			err = stream.decoder.Decode(&n.Tag)
		case "type":
			err = stream.decoder.Decode(&n.Type)
		case "returnType":
			err = stream.decoder.Decode(&n.Result)
		case "fixedUnderlyingType":
			err = stream.decoder.Decode(&n.Underlying)
		case "super":
			err = stream.decoder.Decode(&n.Super)
		case "interface":
			err = stream.decoder.Decode(&n.Interface)
		case "getter":
			err = stream.decoder.Decode(&n.Getter)
		case "setter":
			err = stream.decoder.Decode(&n.Setter)
		case "instance":
			err = stream.decoder.Decode(&n.Instance)
		case "isImplicit":
			err = stream.decoder.Decode(&n.Implicit)
		case "variadic":
			err = stream.decoder.Decode(&n.Variadic)
		case "readonly":
			err = stream.decoder.Decode(&n.Readonly)
		case "weak", "assign", "unsafe_unretained":
			var set bool
			err = stream.decoder.Decode(&set)
			n.Unowned = n.Unowned || set
		case "class":
			err = stream.decoder.Decode(&n.ClassProperty)
		case "completeDefinition":
			err = stream.decoder.Decode(&n.Complete)
		case "loc":
			n.Location, err = stream.readLocation()
		case "range":
			err = stream.readRange(n)
		case "inner":
			if err = stream.expect('['); err == nil {
				for stream.decoder.More() {
					var child *node
					child, err = stream.readNode()
					if err != nil {
						break
					}
					if keepChildren(n.Kind) {
						n.Children = append(n.Children, child)
					}
				}
				if err == nil {
					err = stream.expect(']')
				}
			}
		default:
			err = stream.discard()
		}
		if err != nil {
			return nil, err
		}
	}
	if expectError := stream.expect('}'); expectError != nil {
		return nil, expectError
	}
	return n, nil
}

// Keep only declaration facts and evaluated enum expressions. Function bodies,
// typedef type trees and arbitrary expressions are visited then discarded.
func keepChildren(kind string) bool {
	switch kind {
	case "ObjCInterfaceDecl", "ObjCProtocolDecl", "ObjCCategoryDecl", "ObjCMethodDecl", "ObjCPropertyDecl", "ParmVarDecl", "FunctionDecl", "EnumDecl", "EnumConstantDecl", "RecordDecl", "TypedefDecl", "FieldDecl", "ConstantExpr", "ImplicitCastExpr":
		return true
	}
	return false
}
