package ir

// JSONDecodeSchema is a graph, so recursive data types need no runtime type expansion.
// Only the type descriptor is shared with Node; its parser and validator are independent.
type JSONDecodeSchema struct {
	Nodes []JSONDecodeNode `json:"nodes"`
	Root  int              `json:"root"`
}

type JSONDecodeField struct {
	Name      string   `json:"name"`
	NameUnits []uint16 `json:"nameUnits,omitempty"`
	Node      int      `json:"node"`
	Optional  bool     `json:"optional,omitempty"`
}

// JsonLiteralUnits reads the checker's WTF-8 without replacing lone UTF-16 surrogates.
func JsonLiteralUnits(text string) []uint16 {
	units := []uint16{}
	for index := 0; index < len(text); {
		lead := text[index]
		size := 1
		point := uint32(lead)
		switch {
		case lead < 0x80:
		case lead < 0xe0:
			size = 2
			point = uint32(lead&31)<<6 | uint32(text[index+1]&63)
		case lead < 0xf0:
			size = 3
			point = uint32(lead&15)<<12 | uint32(text[index+1]&63)<<6 | uint32(text[index+2]&63)
		default:
			size = 4
			point = uint32(
				lead&7,
			)<<18 | uint32(text[index+1]&63)<<12 | uint32(text[index+2]&63)<<6 | uint32(text[index+3]&63)
		}
		index += size
		if point > 0xffff {
			point -= 0x10000
			units = append(units, uint16(0xd800+(point>>10)), uint16(0xdc00+(point&1023)))
		} else {
			units = append(units, uint16(point))
		}
	}
	return units
}
