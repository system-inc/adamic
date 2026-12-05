package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// The layout cohere's formatter gives a .json file, Prettier's json parser under cohere's options
// (cohere/internal/format/format_options/options.go): four spaces an indent, and a line held to 120 columns where it
// can break.
const (
	indentWidth = 4
	printWidth  = 120
)

// formatted is value as JSON laid out the way cohere formats it, so a file written from it is one cohere leaves alone:
// an object one member a line, an array on its key's line when it fits within the print width with the comma after it
// and one element a line when it doesn't, no trailing commas, and a final newline. It writes what the projects hold,
// objects, scalars, and arrays of strings, booleans and null; an array of numbers (which Prettier packs several to a
// line) or of objects and arrays (which Prettier breaks by rules of their own) is an error, so a field that would
// need them fails here before it writes a file cohere reformats.
func formatted(value project) ([]byte, error) {
	encoded, encodeError := encodedText(value)
	if encodeError != nil {
		return nil, encodeError
	}
	var buffer bytes.Buffer
	if writeError := writeFormatted(&buffer, encoded, 0, 0, 0); writeError != nil {
		return nil, writeError
	}
	buffer.WriteByte('\n')
	return buffer.Bytes(), nil
}

// writeFormatted writes one encoded value at depth, its line already column wide before it and trailing wide after it
// (the comma that follows an object's member), which decides whether an array fits on that line.
func writeFormatted(buffer *bytes.Buffer, encoded json.RawMessage, depth int, column int, trailing int) error {
	switch encoded[0] {
	case '{':
		return writeObject(buffer, encoded, depth)
	case '[':
		var elements []json.RawMessage
		if decodeError := json.Unmarshal(encoded, &elements); decodeError != nil {
			return decodeError
		}
		return writeArray(buffer, elements, depth, column, trailing)
	default:
		buffer.Write(encoded)
		return nil
	}
}

// writeObject writes an object's members one a line, in the order the encoder wrote them, or `{}` when it has none.
func writeObject(buffer *bytes.Buffer, encoded json.RawMessage, depth int) error {
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	if _, openError := decoder.Token(); openError != nil {
		return openError
	}
	if !decoder.More() {
		buffer.WriteString("{}")
		return nil
	}
	buffer.WriteString("{")
	memberIndent := bytes.Repeat([]byte{' '}, (depth+1)*indentWidth)
	for decoder.More() {
		keyToken, keyError := decoder.Token()
		if keyError != nil {
			return keyError
		}
		var member json.RawMessage
		if decodeError := decoder.Decode(&member); decodeError != nil {
			return decodeError
		}
		keyName, isString := keyToken.(string)
		if !isString {
			return fmt.Errorf("an object key that isn't a string: %v", keyToken)
		}
		key, keyEncodeError := encodedText(keyName)
		if keyEncodeError != nil {
			return keyEncodeError
		}
		trailing := 0
		if decoder.More() {
			trailing = len(",")
		}
		buffer.WriteByte('\n')
		buffer.Write(memberIndent)
		buffer.Write(key)
		buffer.WriteString(": ")
		column := len(memberIndent) + utf8.RuneCount(key) + len(": ")
		if writeError := writeFormatted(buffer, member, depth+1, column, trailing); writeError != nil {
			return writeError
		}
		if decoder.More() {
			buffer.WriteByte(',')
		}
	}
	buffer.WriteByte('\n')
	buffer.Write(bytes.Repeat([]byte{' '}, depth*indentWidth))
	buffer.WriteByte('}')
	return nil
}

// writeArray writes an array flat, `["a", "b"]`, when that and what trails it fit on its line, and one element a line
// otherwise. Width is counted in runes, which is Prettier's width for the paths and option values the projects hold.
func writeArray(buffer *bytes.Buffer, elements []json.RawMessage, depth int, column int, trailing int) error {
	if len(elements) == 0 {
		buffer.WriteString("[]")
		return nil
	}
	for _, element := range elements {
		// A string, true, false or null; a number, object or array is laid out by rules this doesn't follow.
		if !bytes.ContainsRune([]byte(`"tfn`), rune(element[0])) {
			return fmt.Errorf("an array element cohere's format lays out by rules this doesn't follow: %s", element)
		}
	}
	var flat bytes.Buffer
	flat.WriteByte('[')
	for index, element := range elements {
		if index > 0 {
			flat.WriteString(", ")
		}
		flat.Write(element)
	}
	flat.WriteByte(']')
	if column+utf8.RuneCount(flat.Bytes())+trailing <= printWidth {
		buffer.Write(flat.Bytes())
		return nil
	}
	elementIndent := bytes.Repeat([]byte{' '}, (depth+1)*indentWidth)
	buffer.WriteByte('[')
	for index, element := range elements {
		buffer.WriteByte('\n')
		buffer.Write(elementIndent)
		buffer.Write(element)
		if index < len(elements)-1 {
			buffer.WriteByte(',')
		}
	}
	buffer.WriteByte('\n')
	buffer.Write(bytes.Repeat([]byte{' '}, depth*indentWidth))
	buffer.WriteByte(']')
	return nil
}

// encodedText is value as compact JSON on one line, `<`, `>` and `&` left as they are rather than escaped for HTML.
func encodedText[Value project | string](value Value) ([]byte, error) {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if encodeError := encoder.Encode(value); encodeError != nil {
		return nil, encodeError
	}
	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n")), nil
}
