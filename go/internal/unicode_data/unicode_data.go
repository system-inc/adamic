// Package unicode_data holds the Unicode Character Database files Adamic's table generators read, pinned to one
// version, so a generator runs with no network: go/compiler/native's case and normalize tables and
// go/internal/unicode_properties' tables. Each file is byte for byte the Unicode Consortium's published file for
// Version, from https://www.unicode.org/Public/<Version>/ucd/ and .../emoji/, under the Unicode License v3, whose text
// is `ucd/UNICODE-LICENSE.txt` beside them. Only the files a generator reads are held.
//
// A file over a megabyte, which a push to a public repository refuses, is held in parts of under a megabyte, split at
// line ends and named <name>.<n>.txt from 1, so File puts it back together; every pin is the sha256 of the published
// file whole.
package unicode_data

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Version is the Unicode version every file is published for.
const Version = "17.0.0"

// Pinned is each file's sha256, of the file as the Unicode Consortium publishes it, whole, by its published name.
var Pinned = map[string]string{
	"UnicodeData.txt":               "2e1efc1dcb59c575eedf5ccae60f95229f706ee6d031835247d843c11d96470c",
	"SpecialCasing.txt":             "efc25faf19de21b92c1194c111c932e03d2a5eaf18194e33f1156e96de4c9588",
	"CaseFolding.txt":               "ff8d8fefbf123574205085d6714c36149eb946d717a0c585c27f0f4ef58c4183",
	"DerivedCoreProperties.txt":     "24c7fed1195c482faaefd5c1e7eb821c5ee1fb6de07ecdbaa64b56a99da22c08",
	"DerivedNormalizationProps.txt": "71fd6a206a2c0cdd41feb6b7f656aa31091db45e9cedc926985d718397f9e488",
	"emoji-sequences.txt":           "12cc8267dc33cbd11ed32bcf6fc5dc2ad9c7a77bae1bdfba2f41b1b9b3ead8dd",
	"emoji-zwj-sequences.txt":       "5b25441daed2322b068c5e70cda522946a4f0274df864445a1965a92e5fc5cad",
}

// LicenseName is the Unicode License v3's file, held beside the files it covers.
const LicenseName = "UNICODE-LICENSE.txt"

// held are the files as the package holds them, under ucd.
//
//go:embed ucd
var held embed.FS

// heldDirectory is the directory held holds them in.
const heldDirectory = "ucd"

// File is the published file name, whole, once its sha256 is the one Pinned holds for it: held whole, or put back
// together from its parts. A name Pinned doesn't hold, a file held neither way, or bytes that aren't the pinned file
// are an error, never a file a generator reads.
func File(name string) ([]byte, error) {
	pin, pinned := Pinned[name]
	if !pinned {
		return nil, fmt.Errorf("unicode_data pins no %s", name)
	}
	content, readError := held.ReadFile(heldDirectory + "/" + name)
	if errors.Is(readError, fs.ErrNotExist) {
		content, readError = joinedParts(name)
	}
	if readError != nil {
		return nil, fmt.Errorf("%s can't be read: %w", name, readError)
	}
	sum := sha256.Sum256(content)
	if got := hex.EncodeToString(sum[:]); got != pin {
		return nil, fmt.Errorf("%s: sha256 %s, want the pinned %s", name, got, pin)
	}
	return content, nil
}

// joinedParts is name put back together from its parts, <stem>.1.txt and on, in order, until a part isn't held. A file
// with no first part isn't held at all.
func joinedParts(name string) ([]byte, error) {
	stem := strings.TrimSuffix(name, ".txt")
	var joined []byte
	for index := 1; ; index++ {
		part, partError := held.ReadFile(fmt.Sprintf("%s/%s.%d.txt", heldDirectory, stem, index))
		if errors.Is(partError, fs.ErrNotExist) && index > 1 {
			return joined, nil
		}
		if partError != nil {
			return nil, partError
		}
		joined = append(joined, part...)
	}
}
