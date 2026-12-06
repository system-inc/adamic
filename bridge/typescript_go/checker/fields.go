package checker

import (
	"strconv"
	"strings"
)

// Each field is decimal UTF-16 length LF text. The enclosing C buffer is UTF-8.
type fields struct{ strings.Builder }

func (fields *fields) text(text string) {
	units := 0
	for _, character := range text {
		units++
		if character > 65535 {
			units++
		}
	}
	var digits [20]byte
	fields.Write(strconv.AppendInt(digits[:0], int64(units), 10))
	fields.WriteByte('\n')
	fields.WriteString(text)
}

func (fields *fields) number(number uint64) {
	var digits [20]byte
	value := strconv.AppendUint(digits[:0], number, 10)
	// Numeric fields contain ASCII only; no formatting or rune allocation is needed.
	var length [2]byte
	fields.Write(strconv.AppendInt(length[:0], int64(len(value)), 10))
	fields.WriteByte('\n')
	fields.Write(value)
}

func (fields *fields) yes(answer bool) {
	if answer {
		fields.number(1)
	} else {
		fields.number(0)
	}
}

func (fields *fields) ids(ids []uint64) {
	fields.number(uint64(len(ids)))
	for _, id := range ids {
		fields.number(id)
	}
}
