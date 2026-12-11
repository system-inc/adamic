package renames

import "slices"

// spellingIndex finds every old spelling a line holds in one walk over it: a trie of the spellings' old texts, walked
// from each byte of the line, so a line is read once however many spellings there are. A walk stops where the line
// leaves every old text, so it reads no further than the longest one.
type spellingIndex struct {
	// first is the node each byte leads to from the root, 0 for none, the step every byte of a line takes.
	first [256]int32
	// next is each later step, a node and a byte to the node they lead to.
	next map[uint64]int32
	// ends are, at each node, the positions in spellings of the spellings whose old text ends there, in order.
	ends [][]int
}

// newSpellingIndex builds the trie of every spelling's old text.
func newSpellingIndex(spellings []spelling) spellingIndex {
	index := spellingIndex{next: map[uint64]int32{}, ends: [][]int{nil}}
	for position, each := range spellings {
		node := int32(0)
		for offset := 0; offset < len(each.oldText); offset++ {
			step := index.step(node, each.oldText[offset])
			if step == 0 {
				step = int32(len(index.ends))
				index.ends = append(index.ends, nil)
				if node == 0 {
					index.first[each.oldText[offset]] = step
				} else {
					index.next[uint64(node)<<8|uint64(each.oldText[offset])] = step
				}
			}
			node = step
		}
		index.ends[node] = append(index.ends[node], position)
	}
	return index
}

// step answers the node a byte leads to from node, 0 for none.
func (index *spellingIndex) step(node int32, character byte) int32 {
	if node == 0 {
		return index.first[character]
	}
	return index.next[uint64(node)<<8|uint64(character)]
}

// spellingsIn answers the positions in spellings of every spelling whose old text the line holds, in order, each once.
func (index *spellingIndex) spellingsIn(line []byte) []int {
	var found []int
	for start := range line {
		for node, offset := index.first[line[start]], start+1; node != 0; offset++ {
			found = append(found, index.ends[node]...)
			if offset == len(line) {
				break
			}
			node = index.next[uint64(node)<<8|uint64(line[offset])]
		}
	}
	if len(found) > 1 {
		slices.Sort(found)
		found = slices.Compact(found)
	}
	return found
}
