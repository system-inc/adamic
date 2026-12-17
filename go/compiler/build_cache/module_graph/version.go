package module_graph

import "strings"

// identifierBytes are the bytes a prerelease's identifiers are made of.
const identifierBytes = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-"

// compareVersions orders two module versions as semantic versions, as golang.org/x/mod/semver.Compare does: -1, 0 or
// +1. A pseudo-version is a prerelease, so it orders below its release; build metadata (+incompatible) is ignored; v1
// and v1.2 are shorthands for v1.0.0 and v1.2.0. A version that isn't one orders below every version that is, and
// equal to every other that isn't.
func compareVersions(left, right string) int {
	leftParts, leftValid := versionParts(left)
	rightParts, rightValid := versionParts(right)
	switch {
	case !leftValid && !rightValid:
		return 0
	case !leftValid:
		return -1
	case !rightValid:
		return 1
	}
	for index := range 3 {
		if order := compareNumbers(leftParts[index], rightParts[index]); order != 0 {
			return order
		}
	}
	return comparePrereleases(leftParts[3], rightParts[3])
}

// versionParts is a version's major, minor and patch numbers and its prerelease, without its build metadata, or false
// when it isn't a semantic version.
func versionParts(version string) ([4]string, bool) {
	var parts [4]string
	rest, found := strings.CutPrefix(version, "v")
	if !found {
		return parts, false
	}
	if before, _, hasBuild := strings.Cut(rest, "+"); hasBuild {
		rest = before
	}
	core, prerelease, hasPrerelease := strings.Cut(rest, "-")
	numbers := strings.Split(core, ".")
	if len(numbers) > 3 || hasPrerelease && len(numbers) != 3 {
		return parts, false
	}
	for index := range 3 {
		parts[index] = "0"
		if index < len(numbers) {
			if !isNumber(numbers[index]) {
				return parts, false
			}
			parts[index] = numbers[index]
		}
	}
	if hasPrerelease {
		for _, identifier := range strings.Split(prerelease, ".") {
			if identifier == "" || strings.Trim(identifier, identifierBytes) != "" ||
				isDigits(identifier) && !isNumber(identifier) {
				return parts, false
			}
		}
		parts[3] = prerelease
	}
	return parts, true
}

// comparePrereleases orders two prereleases, "" being none, which orders above every prerelease: identifier by
// identifier, a numeric one below one that isn't, numeric ones by value, others by their bytes, and a prerelease that
// runs out first below the other.
func comparePrereleases(left, right string) int {
	switch {
	case left == right:
		return 0
	case left == "":
		return 1
	case right == "":
		return -1
	}
	leftIdentifiers, rightIdentifiers := strings.Split(left, "."), strings.Split(right, ".")
	for index := 0; index < len(leftIdentifiers) && index < len(rightIdentifiers); index++ {
		one, other := leftIdentifiers[index], rightIdentifiers[index]
		switch oneNumeric, otherNumeric := isDigits(one), isDigits(other); {
		case oneNumeric && otherNumeric:
			if order := compareNumbers(one, other); order != 0 {
				return order
			}
		case oneNumeric:
			return -1
		case otherNumeric:
			return 1
		default:
			if order := strings.Compare(one, other); order != 0 {
				return order
			}
		}
	}
	switch {
	case len(leftIdentifiers) < len(rightIdentifiers):
		return -1
	case len(leftIdentifiers) > len(rightIdentifiers):
		return 1
	}
	return 0
}

// compareNumbers orders two decimal numbers without leading zeros, of any length.
func compareNumbers(left, right string) int {
	if len(left) != len(right) {
		if len(left) < len(right) {
			return -1
		}
		return 1
	}
	return strings.Compare(left, right)
}

// isNumber says whether text is a decimal number as a semantic version writes one: digits, with no leading zero.
func isNumber(text string) bool {
	return isDigits(text) && (text == "0" || text[0] != '0')
}

// isDigits says whether text is one or more decimal digits.
func isDigits(text string) bool {
	return text != "" && strings.Trim(text, "0123456789") == ""
}
