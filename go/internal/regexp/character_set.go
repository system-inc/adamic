package regexp

import (
	"slices"
	"sort"
)

type characterSet struct {
	ranges  []RuneRange
	strings [][]rune
}

func (set characterSet) contains(character rune) bool {
	index := sort.Search(len(set.ranges), func(index int) bool { return set.ranges[index].To >= character })
	return index < len(set.ranges) && set.ranges[index].From <= character
}

func (set characterSet) match(input []uint16, position, dir int, flags Flags) []int {
	var positions []int
	for _, setString := range set.strings {
		at := position
		ok := true
		for offset := 0; offset < len(setString); offset++ {
			index := offset
			if dir < 0 {
				index = len(setString) - 1 - offset
			}
			character, next, exists := readCharacter(input, at, dir, unicodeMode(flags))
			if !exists || canonicalize(character, flags) != setString[index] {
				ok = false
				break
			}
			at = next
		}
		if ok {
			positions = append(positions, at)
		}
	}
	character, next, exists := readCharacter(input, position, dir, unicodeMode(flags))
	if exists && set.contains(canonicalize(character, flags)) {
		positions = append(positions, next)
	}
	sort.SliceStable(
		positions,
		func(left, right int) bool { return abs(positions[left]-position) > abs(positions[right]-position) },
	)
	return slices.Compact(positions)
}
