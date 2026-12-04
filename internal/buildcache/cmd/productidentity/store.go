package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type store struct {
	directory string
	mutex     sync.Mutex
	conflicts []string
}

func (store *store) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	parts := strings.SplitN(strings.TrimPrefix(request.URL.Path, "/"), "/", 2)
	if len(parts) != 2 || !storeName.MatchString(parts[0]) || strings.Contains(request.URL.Path, "..") {
		http.NotFound(writer, request)
		return
	}
	name, object := parts[0], parts[1]
	if request.Method == http.MethodPut {
		store.write(writer, request, name, strings.TrimPrefix(object, "write/"))
		return
	}
	content, readError := os.ReadFile(filepath.Join(store.directory, name, filepath.FromSlash(object)))
	if readError != nil {
		http.NotFound(writer, request)
		return
	}
	// Ignored: the client holds every blob to its hash and every ref to a blob it can read, so an answer cut short is
	// refused at that end, and its run reports the failure.
	writer.Write(content)
}

func (store *store) write(writer http.ResponseWriter, request *http.Request, name, object string) {
	if request.Header.Get("Authorization") != "Bearer "+token {
		http.Error(writer, "forbidden", http.StatusForbidden)
		return
	}
	content, readError := io.ReadAll(request.Body)
	if readError != nil {
		http.Error(writer, readError.Error(), http.StatusBadRequest)
		return
	}
	path := filepath.Join(store.directory, name, filepath.FromSlash(object))
	switch {
	case strings.HasPrefix(object, "blobs/"):
		if sum := sha256.Sum256(content); "blobs/"+hex.EncodeToString(sum[:]) != object {
			http.Error(writer, "a blob must be its hash", http.StatusBadRequest)
			return
		}
	case strings.HasPrefix(object, "refs/"):
		if _, statError := os.Stat(filepath.Join(store.directory, name, "blobs", string(content))); statError != nil {
			http.Error(writer, "a ref must name a held blob", http.StatusConflict)
			return
		}
		if held, readError := os.ReadFile(path); readError == nil {
			if !bytes.Equal(held, content) {
				store.conflicts = append(
					store.conflicts,
					fmt.Sprintf("%s %s was published as manifest %s, then as %s", name, object, held, content),
				)
				http.Error(writer, "a ref never changes", http.StatusConflict)
				return
			}
			writer.WriteHeader(http.StatusOK)
			return
		}
	default:
		http.NotFound(writer, request)
		return
	}
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
		http.Error(writer, createDirectoryError.Error(), http.StatusInternalServerError)
		return
	}
	if writeError := os.WriteFile(path, content, 0o644); writeError != nil {
		http.Error(writer, writeError.Error(), http.StatusInternalServerError)
		return
	}
	writer.WriteHeader(http.StatusCreated)
}

// products reads every product a store's namespace refers to, from its manifest.
func (store *store) products(name, namespace string) (map[string]product, error) {
	products := map[string]product{}
	references, readDirectoryError := os.ReadDir(filepath.Join(store.directory, name, "refs", namespace))
	if errors.Is(readDirectoryError, fs.ErrNotExist) {
		return products, nil
	} else if readDirectoryError != nil {
		return nil, readDirectoryError
	}
	blobs := filepath.Join(store.directory, name, "blobs")
	for _, reference := range references {
		sum, readError := os.ReadFile(filepath.Join(store.directory, name, "refs", namespace, reference.Name()))
		if readError != nil {
			return nil, readError
		}
		encoded, readError := os.ReadFile(filepath.Join(blobs, strings.TrimSpace(string(sum))))
		if readError != nil {
			return nil, readError
		}
		var stored struct {
			Key, Name string
			Files     []struct {
				Path   string
				Sha256 string `json:"sha256"`
				Mode   uint32
			}
		}
		if decodeError := json.Unmarshal(encoded, &stored); decodeError != nil {
			return nil, decodeError
		}
		found := product{name: stored.Name, content: func(path string) ([]byte, error) {
			for _, file := range stored.Files {
				if file.Path == path {
					return os.ReadFile(filepath.Join(blobs, file.Sha256))
				}
			}
			return nil, fs.ErrNotExist
		}}
		for _, file := range stored.Files {
			found.files = append(found.files, productFile{path: file.Path, sha256: file.Sha256, mode: file.Mode})
		}
		sort.Slice(found.files, func(left, right int) bool { return found.files[left].path < found.files[right].path })
		products[reference.Name()] = found
	}
	return products, nil
}
