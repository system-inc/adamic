package ir

import (
	"bytes"
	"encoding/gob"
	"fmt"
)

type GeneratedType struct {
	Name     string
	identity *runtimeIdentity
}

func (generated *GeneratedType) RuntimeBreaksCycles() bool {
	return generated != nil && (generated.identity == asyncFrameIdentity ||
		generated.identity == asyncPromiseIdentity ||
		generated.identity == asyncReactionIdentity)
}

// GobEncode writes the type's name and which canonical identity it has, which the cycle finder reads
// (RuntimeBreaksCycles) and gob would otherwise drop.
func (generated GeneratedType) GobEncode() ([]byte, error) {
	wire := generatedTypeWire{Name: generated.Name}
	if generated.identity != nil {
		wire.Identity = generated.identity.kind
	}
	var encoded bytes.Buffer
	encodeError := gob.NewEncoder(&encoded).Encode(wire)
	return encoded.Bytes(), encodeError
}

// GobDecode reads what GobEncode wrote, back to the one canonical identity of its kind.
func (generated *GeneratedType) GobDecode(data []byte) error {
	var wire generatedTypeWire
	if decodeError := gob.NewDecoder(bytes.NewReader(data)).Decode(&wire); decodeError != nil {
		return decodeError
	}
	generated.Name, generated.identity = wire.Name, nil
	if wire.Identity == 0 {
		return nil
	}
	for _, identity := range []*runtimeIdentity{asyncFrameIdentity, asyncPromiseIdentity, asyncReactionIdentity} {
		if identity.kind == wire.Identity {
			generated.identity = identity
			return nil
		}
	}
	return fmt.Errorf("ir: GeneratedType %s has no identity of kind %d", wire.Name, wire.Identity)
}
