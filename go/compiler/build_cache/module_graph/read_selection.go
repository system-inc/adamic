package module_graph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// ReadSelection is the Selection that output holds, what `go list -mod=readonly -m -json all` prints under a graph's
// workspace: one JSON object for each module, in the order go lists them. Its callers run go, since a Value never does,
// and hand the answer in. An object go printed that doesn't decode is an error, never a module left out.
func ReadSelection(output []byte) (Selection, error) {
	selection := Selection{}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var each Module
		if decodeError := decoder.Decode(&each); errors.Is(decodeError, io.EOF) {
			return selection, nil
		} else if decodeError != nil {
			return nil, fmt.Errorf("go list -m all: %w", decodeError)
		}
		selection[each.Path] = each
	}
}
