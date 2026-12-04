// adamic-gocacheprog implements Go's `GOCACHEPROG` protocol (Go 1.24+).
package main

import (
	"bufio"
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
	"strings"
	"sync"
	"time"
)

// These wire fields follow cmd/go/internal/cacheprog. Body is a separate
// base64 JSON string, present only when BodySize > 0.
type request struct {
	Id       int64 `json:"ID"`
	Command  string
	ActionId []byte `json:"ActionID"`
	OutputId []byte `json:"OutputID"`
	BodySize int64
}

type response struct {
	Id            int64    `json:"ID"`
	Error         string   `json:"Err,omitempty"`
	KnownCommands []string `json:",omitempty"`
	Miss          bool     `json:",omitempty"`
	OutputId      []byte   `json:"OutputID,omitempty"`
	Size          int64    `json:",omitempty"`
	DiskPath      string   `json:",omitempty"`
}

type record struct {
	OutputId []byte `json:"output_id"`
	Size     int64  `json:"size"`
	Sha256   string `json:"sha256"`
}

type cache struct {
	dir, store, writer, token, namespace string
	client                               *http.Client
	stderr                               io.Writer
	logMutex                             sync.Mutex
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// newCache is the cache the environment names, saying what it notes on the way, such as a token it can't read, to
// stderr.
func newCache(stderr io.Writer) (*cache, error) {
	// A user without a cache directory keeps the cache under the temporary directory instead.
	root, userCacheDirectoryError := os.UserCacheDir()
	if userCacheDirectoryError != nil {
		root = os.TempDir()
	}
	dir, absolutePathError := filepath.Abs(env("ADAMIC_GOCACHE_DIR", filepath.Join(root, "adamic-gocache")))
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	if createDirectoryError := os.MkdirAll(dir, 0o700); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	cache := &cache{
		dir:       dir,
		store:     strings.TrimRight(env("ADAMIC_GOCACHE_STORE", "https://artifacts.loom.system.inc"), "/"),
		writer:    strings.TrimRight(env("ADAMIC_GOCACHE_WRITE", "https://runs.loom.system.inc/public"), "/"),
		namespace: "gocache-candidate",
		stderr:    stderr,
		// The timeout covers reading the body, and a linked test binary is tens of megabytes: at 3 s a cold
		// instance on a slow link missed every large output. A miss is always safe, only slower.
		client: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(request *http.Request, via []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if os.Getenv("ADAMIC_GOCACHE_TRUST") == "main" {
		cache.namespace = "gocache"
	}
	if cache.store == "off" {
		cache.store = ""
	}
	if path := os.Getenv("ADAMIC_GOCACHE_TOKEN"); path != "" {
		content, readError := os.ReadFile(path)
		if readError == nil {
			cache.token = strings.TrimSpace(string(content))
		} else {
			cache.log("token unavailable: %v", readError)
		}
	}
	return cache, nil
}

func (cache *cache) log(format string, arguments ...any) {
	cache.logMutex.Lock()
	defer cache.logMutex.Unlock()
	// Ignored: the log is go's stderr, which go shows its user, and a line that can't reach it has nowhere else to go;
	// every answer the cache gives go goes out on stdout either way.
	fmt.Fprintf(cache.stderr, "adamic-gocacheprog: "+format+"\n", arguments...)
}

func digest(content []byte) string { sum := sha256.Sum256(content); return hex.EncodeToString(sum[:]) }
func validHash(text string) bool {
	decoded, decodeStringError := hex.DecodeString(text)
	return decodeStringError == nil && len(decoded) == sha256.Size && text == strings.ToLower(text)
}

func atomicFile(path string, content []byte) (atomicFileError error) {
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
		return createDirectoryError
	}
	file, temporaryFileError := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if temporaryFileError != nil {
		return temporaryFileError
	}
	// The temporary file is gone once the rename lands it at path, so only a failed write leaves one to remove.
	defer func() {
		if removeError := os.Remove(file.Name()); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			atomicFileError = errors.Join(atomicFileError, removeError)
		}
	}()
	if _, writeError := file.Write(content); writeError != nil {
		return errors.Join(writeError, file.Close())
	}
	if closeError := file.Close(); closeError != nil {
		return closeError
	}
	return os.Rename(file.Name(), path)
}

func (cache *cache) blobPath(hash string) string { return filepath.Join(cache.dir, "blobs", hash) }
func (cache *cache) referencePath(ns, action string) string {
	return filepath.Join(cache.dir, "refs", ns, action)
}
func (cache *cache) check(content []byte, hash string) bool {
	if actual := digest(content); actual != hash {
		cache.log("cache poisoning: blob %s has sha256 %s", hash, actual)
		return false
	}
	return true
}

func (cache *cache) readRemote(path string, limit int64) ([]byte, bool) {
	httpResponse, getError := cache.client.Get(cache.store + path)
	if getError != nil {
		return nil, false
	}
	// Ignored: the body is only read, and what was read is judged whole by its length and hash, so a failed close
	// changes nothing this returns.
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode != http.StatusOK {
		return nil, false
	}
	content, readError := io.ReadAll(io.LimitReader(httpResponse.Body, limit+1))
	return content, readError == nil && int64(len(content)) <= limit
}

// poisoned distinguishes corruption from an ordinary miss: once corruption is
// detected, the entire get misses instead of falling through to another ref.
func (cache *cache) blob(hash string, limit int64) (body []byte, ok, poisoned bool) {
	if !validHash(hash) {
		return nil, false, false
	}
	if content, readError := os.ReadFile(cache.blobPath(hash)); readError == nil {
		if !cache.check(content, hash) {
			return nil, false, true
		}
		if int64(len(content)) <= limit {
			return content, true, false
		}
		return nil, false, false
	}
	if cache.store == "" {
		return nil, false, false
	}
	remote, ok := cache.readRemote("/blobs/"+hash, limit)
	if int64(len(remote)) > limit {
		cache.log("cache poisoning: blob %s exceeds size limit %d", hash, limit)
		return nil, false, true
	}
	if !ok {
		return nil, false, false
	}
	if !cache.check(remote, hash) {
		return nil, false, true
	}
	return remote, true, false
}

func (cache *cache) get(incoming request) response {
	out := response{Id: incoming.Id, Miss: true}
	if len(incoming.ActionId) != sha256.Size {
		return out
	}
	action := hex.EncodeToString(incoming.ActionId)
	namespaces := []string{"gocache"}
	if cache.namespace != "gocache" {
		namespaces = append(namespaces, "gocache-candidate")
	}
	// Check all permitted local entries before making any network request.
	for _, remote := range []bool{false, true} {
		if remote && cache.store == "" {
			break
		}
		for _, ns := range namespaces {
			var reference []byte
			if remote {
				var ok bool
				reference, ok = cache.readRemote("/refs/"+ns+"/"+action, 256)
				if !ok {
					continue
				}
			} else {
				var readError error
				reference, readError = os.ReadFile(cache.referencePath(ns, action))
				if readError != nil {
					continue
				}
			}
			hash := strings.TrimSpace(string(reference))
			if !validHash(hash) {
				continue
			}
			var rb []byte
			var ok bool
			if remote {
				var poisoned bool
				rb, ok, poisoned = cache.blob(hash, 4096)
				if poisoned {
					return out
				}
			} else {
				// A record this can't read is a miss on this reference, as one never written is.
				var readError error
				rb, readError = os.ReadFile(cache.blobPath(hash))
				if readError != nil {
					continue
				}
				if !cache.check(rb, hash) {
					return out
				}
				ok = true
			}
			if !ok {
				continue
			}
			var record record
			if json.Unmarshal(rb, &record) != nil ||
				len(record.OutputId) != sha256.Size ||
				record.Size < 0 ||
				record.Size == int64(^uint64(0)>>1) ||
				!validHash(record.Sha256) ||
				hex.EncodeToString(record.OutputId) != record.Sha256 {
				continue
			}
			var body []byte
			if remote {
				var poisoned bool
				body, ok, poisoned = cache.blob(record.Sha256, record.Size)
				if poisoned {
					return out
				}
			} else {
				// A body this can't read is a miss on this reference, as one never written is.
				var readError error
				body, readError = os.ReadFile(cache.blobPath(record.Sha256))
				if readError != nil {
					continue
				}
				if !cache.check(body, record.Sha256) {
					return out
				}
				ok = true
			}
			if !ok || int64(len(body)) != record.Size {
				continue
			}
			if remote {
				if atomicFileError := atomicFile(cache.blobPath(record.Sha256), body); atomicFileError != nil {
					continue
				}
				if atomicFileError := atomicFile(cache.blobPath(hash), rb); atomicFileError == nil {
					// The answer stands without the local reference; the next get reads the store again.
					if referenceError := atomicFile(
						cache.referencePath(ns, action),
						[]byte(hash),
					); referenceError != nil {
						cache.log("local ref: %v", referenceError)
					}
				}
			}
			return response{
				Id:       incoming.Id,
				OutputId: record.OutputId,
				Size:     record.Size,
				DiskPath: cache.blobPath(record.Sha256),
			}
		}
	}
	return out
}

func (cache *cache) upload(path string, body []byte) bool {
	request, newRequestError := http.NewRequest(http.MethodPut, cache.writer+path, bytes.NewReader(body))
	if newRequestError != nil {
		cache.log("write: %v", newRequestError)
		return false
	}
	request.Header.Set("Authorization", "Bearer "+cache.token)
	httpResponse, requestError := cache.client.Do(request)
	if requestError != nil {
		cache.log("write: %v", requestError)
		return false
	}
	// Ignored: the status alone decides the write, so a body that fails to close changes nothing this returns.
	defer httpResponse.Body.Close()
	// Ignored: the body is drained only so the connection can carry the next write, and the status alone decides this
	// one, so a drain that fails changes nothing this returns.
	io.Copy(io.Discard, io.LimitReader(httpResponse.Body, 4096))
	if httpResponse.StatusCode == 200 || httpResponse.StatusCode == 201 {
		return true
	}
	if httpResponse.StatusCode == 409 && strings.HasPrefix(path, "/refs/") {
		cache.log("ref conflict: %s already holds a different record; keeping local entry", path)
	} else {
		cache.log("write %s: HTTP %d", path, httpResponse.StatusCode)
	}
	return false
}

func (cache *cache) put(incoming request, body []byte) response {
	out := response{Id: incoming.Id}
	hash := digest(body)
	if len(incoming.ActionId) != sha256.Size ||
		hex.EncodeToString(incoming.OutputId) != hash ||
		incoming.BodySize != int64(len(body)) {
		out.Error = "invalid put IDs or body size"
		return out
	}
	record := record{OutputId: incoming.OutputId, Size: int64(len(body)), Sha256: hash}
	rb, marshalError := json.Marshal(record)
	if marshalError != nil {
		// Invariant: a record holds only bytes, an integer and a string, each of which json always encodes.
		panic(marshalError)
	}
	rh := digest(rb)
	action := hex.EncodeToString(incoming.ActionId)
	if atomicFileError := atomicFile(cache.blobPath(hash), body); atomicFileError != nil {
		out.Error = atomicFileError.Error()
		return out
	}
	out.DiskPath = cache.blobPath(hash)
	if atomicFileError := atomicFile(cache.blobPath(rh), rb); atomicFileError != nil {
		cache.log("local record: %v", atomicFileError)
	} else if atomicFileError = atomicFile(
		cache.referencePath(cache.namespace, action),
		[]byte(rh),
	); atomicFileError != nil {
		cache.log("local ref: %v", atomicFileError)
	}
	if cache.store != "" && cache.token != "" && cache.upload("/blobs/"+hash, body) && cache.upload("/blobs/"+rh, rb) {
		cache.upload("/refs/"+cache.namespace+"/"+action, []byte(rh))
	}
	return out
}

// serve frames the stream by lines rather than with one json.Decoder. Go writes
// each request as a JSON line plus a blank line, and a put body as a quoted
// base64 line. If the body file changes size or fails to read mid-copy, go
// abandons the put without writing the closing quote, forgets its ID, and
// writes the next request straight after the truncated base64. That put must
// never be answered: go treats a response for an unknown ID as fatal.
func serve(cache *cache, input io.Reader, output io.Writer) error {
	in, enc := bufio.NewReader(input), json.NewEncoder(output)
	if encodeError := enc.Encode(response{KnownCommands: []string{"get", "put", "close"}}); encodeError != nil {
		return encodeError
	}
	var waitGroup sync.WaitGroup
	var mutex sync.Mutex
	send := func(response response) {
		mutex.Lock()
		defer mutex.Unlock()
		if encodeError := enc.Encode(response); encodeError != nil {
			cache.log("protocol output: %v", encodeError)
		}
	}
	// Bodies run to tens of megabytes, so lines are read whole, never through a
	// bufio.Scanner token limit. carry holds a request that followed an
	// abandoned body on the same line.
	var carry []byte
	next := func() ([]byte, error) {
		if line := carry; line != nil {
			carry = nil
			return line, nil
		}
		for {
			line, readBytesError := in.ReadBytes('\n')
			if line = bytes.TrimSpace(line); len(line) > 0 {
				return line, nil
			}
			if readBytesError != nil {
				return nil, readBytesError
			}
		}
	}
	slots := make(chan struct{}, 16)
	for {
		line, nextError := next()
		if nextError != nil {
			waitGroup.Wait()
			if nextError == io.EOF {
				return nil
			}
			return nextError
		}
		var incoming request
		if decodeError := json.Unmarshal(line, &incoming); decodeError != nil {
			waitGroup.Wait()
			return decodeError
		}
		var body []byte
		if incoming.Command == "put" && incoming.BodySize > 0 {
			line, nextError := next()
			if nextError != nil && nextError != io.EOF {
				waitGroup.Wait()
				return nextError
			}
			// Base64 never holds a quote or a brace, so a body line that is not one
			// closed string is a put go abandoned, possibly with EOF right behind it.
			brace := bytes.IndexByte(line, '{')
			if len(line) >= 2 && line[0] == '"' && line[len(line)-1] == '"' && brace < 0 {
				if decodeError := json.Unmarshal(line, &body); decodeError != nil {
					waitGroup.Wait()
					return decodeError
				}
			} else if len(line) == 0 || line[0] == '"' {
				arrived := max(len(line)-1, 0)
				if brace >= 0 {
					arrived, carry = brace-1, line[brace:]
				}
				cache.log(
					"put %d abandoned mid-body by go: action %x, BodySize %d, %d base64 bytes arrived; dropped without a response",
					incoming.Id,
					incoming.ActionId,
					incoming.BodySize,
					arrived,
				)
				continue
			} else {
				waitGroup.Wait()
				return fmt.Errorf("put %d: body is not a JSON string", incoming.Id)
			}
		}
		if incoming.Command == "close" {
			waitGroup.Wait()
			send(response{Id: incoming.Id})
			return nil
		}
		slots <- struct{}{}
		waitGroup.Add(1)
		go func(incoming request, body []byte) {
			defer waitGroup.Done()
			defer func() { <-slots }()
			switch incoming.Command {
			case "get":
				send(cache.get(incoming))
			case "put":
				send(cache.put(incoming, body))
			default:
				send(response{Id: incoming.Id, Error: "unknown command"})
			}
		}(incoming, body)
	}
}

// run answers go's requests from input on output, with the cache's notes on stderr, until go closes the stream.
// stdout is the protocol go reads, so main, or the test that stands in for it, hands its own streams in.
func run(input io.Reader, output io.Writer, stderr io.Writer) error {
	cache, newCacheError := newCache(stderr)
	if newCacheError != nil {
		return newCacheError
	}
	return serve(cache, input, output)
}

func main() {
	if runError := run(os.Stdin, os.Stdout, os.Stderr); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "adamic-gocacheprog:", runError)
		os.Exit(1)
	}
}
