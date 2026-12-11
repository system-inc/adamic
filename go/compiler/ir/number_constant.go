package ir

import (
	"encoding/binary"
	"fmt"
	"math"
)

type NumberConstant struct{ Value float64 }

func (NumberConstant) Type() Type { return Number }

// GobEncode writes a constant as its IEEE bits, eight bytes, big-endian.
func (constant NumberConstant) GobEncode() ([]byte, error) {
	return binary.BigEndian.AppendUint64(nil, math.Float64bits(constant.Value)), nil
}

// GobDecode reads what GobEncode wrote.
func (constant *NumberConstant) GobDecode(data []byte) error {
	if len(data) != 8 {
		return fmt.Errorf("ir: a NumberConstant is 8 bytes, read %d", len(data))
	}
	constant.Value = math.Float64frombits(binary.BigEndian.Uint64(data))
	return nil
}

func (NumberConstant) node() {}
