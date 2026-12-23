package build_cache

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
)

// auditLists holds each ADAMIC_BUILD_AUDIT_KEYS file this process read, by its path, as its read.
var auditLists sync.Map

// auditListed says whether nameKey is one ADAMIC_BUILD_AUDIT_KEYS's file lists, one name key a line: a product a tree
// built and a check rebuilds on its local hit (#earlycut's sampled key check). Unset lists nothing. A file named that
// can't be read is the lookup's error, naming it, since a check that audits nothing would read clean (Tests' must). The
// file is read once a process, by its path (auditLists).
func auditListed(nameKey string) (bool, error) {
	path := os.Getenv("ADAMIC_BUILD_AUDIT_KEYS")
	if path == "" {
		return false, nil
	}
	read, _ := auditLists.LoadOrStore(path, sync.OnceValues(func() ([]string, error) {
		content, readError := os.ReadFile(path)
		if readError != nil {
			return nil, fmt.Errorf("the audit's list of name keys (ADAMIC_BUILD_AUDIT_KEYS): %w", readError)
		}
		return strings.Fields(string(content)), nil
	}))
	readList, isRead := read.(func() ([]string, error))
	if !isRead {
		// Invariant: auditLists holds only the read this function stores.
		panic(fmt.Sprintf("build_cache: auditLists holds %T for %s", read, path))
	}
	listed, readError := readList()
	return slices.Contains(listed, nameKey), readError
}

// auditHit rebuilds a product found in the cache, directory under key, into a new directory under the process's
// temporary directory, never beside the product, so a build that bakes in a path its key doesn't name differs too
// (Tests' change 2), and appends the audit line Loom reads (builder.AuditTree's auditLine) to $ADAMIC_BUILD_LOG: clean
// with the digest, or mismatch with the stored digest, the rebuilt one and where the rebuilt copy is kept, followed on
// a mismatch by an audit-difference line naming the first differing file and its section (firstDifference). A rebuild
// that fails is the lookup's error, since nothing was compared.
func auditHit(key, name, directory string, build func(directory string) error) error {
	rebuilt, temporaryDirectoryError := os.MkdirTemp("", ".audit-"+key[:12]+"-")
	if temporaryDirectoryError != nil {
		return temporaryDirectoryError
	}
	// The rebuilt copy is kept only on a mismatch; on a failure it goes, and a copy that won't go joins the failure.
	failed := func(auditError error) error {
		if removeError := os.RemoveAll(rebuilt); removeError != nil {
			return errors.Join(auditError, fmt.Errorf("removing the rebuilt copy %s: %w", rebuilt, removeError))
		}
		return auditError
	}
	if buildError := build(rebuilt); buildError != nil {
		return failed(fmt.Errorf("audit of %s (%s): its rebuild failed: %w", key[:12], name, buildError))
	}
	stored, productDigestError := productDigest(directory)
	if productDigestError != nil {
		return failed(productDigestError)
	}
	fresh, productDigestError := productDigest(rebuilt)
	if productDigestError != nil {
		return failed(productDigestError)
	}
	loggedName := strings.ReplaceAll(name, " ", "_")
	if fresh == stored {
		// The audit is clean either way; a rebuilt copy that won't go is noted on a line of its own, never an audit
		// line, whose fields Loom reads.
		if removeError := os.RemoveAll(rebuilt); removeError != nil {
			note("removing the rebuilt copy %s of a clean audit: %v", rebuilt, removeError)
		}
		note("audit %s %s clean %s", loggedName, key, stored)
		return nil
	}
	note("audit %s %s mismatch %s %s %s", loggedName, key, stored, fresh, rebuilt)
	// Where the two copies first differ, on a line of its own after the mismatch line, whose fields Loom reads and
	// which stays as it was: a path baked into a binary is found where it lands, in a file and a section, without
	// unpacking the two copies by hand. A difference that can't be read is said so; the mismatch stands either way.
	where, firstDifferenceError := firstDifference(directory, rebuilt)
	if firstDifferenceError != nil {
		where = "unread: " + firstDifferenceError.Error()
	}
	note("audit-difference %s %s %s", loggedName, key, where)
	return nil
}
