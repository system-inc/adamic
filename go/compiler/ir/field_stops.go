package ir

// FieldHeldBareStop is native's stop where a field read as a union is held as a bare number or boolean, whose bits
// aren't an address (Adamic, Dec 23, #nsg2vpm; lifted by #wrgk8wr, where the read boxes it). Native says its site in
// front and the field's name behind. The JavaScript backend answers as Node does, so this form is native's alone.
const FieldHeldBareStop = "a field held as a bare number or boolean isn't read through a wider type yet"

// FieldHeldWrittenStop is the write's half: native's stop where the object holds a field another way than the value
// being written, so the store would let go of bits that aren't an address, or leave a number where one is followed
// (Adamic, Dec 23, #20e582f; lifted by #wrgk8wr). Native says its site in front and the field's name behind.
const FieldHeldWrittenStop = "a field held another way isn't written through a wider type yet"
