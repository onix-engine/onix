//go:build js && wasm && !wechat

package fs

import (
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	iofs "io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"syscall/js"
	"time"
)

const (
	indexedDBName    = "onix-filesystem"
	indexedDBVersion = 1
	indexedDBStore   = "entries"
)

type webBackend struct {
	db   js.Value
	root string
	mu   sync.Mutex
}

type webRecord struct {
	data      js.Value
	path      string
	size      int64
	modified  int64
	directory bool
}

func platformDefaultRoot() (string, error) {
	return ".", nil
}

func newPlatformBackend(root string) (backend, error) {
	if !iofs.ValidPath(root) || strings.ContainsRune(root, '\\') {
		return nil, errutil.Quoted("invalid virtual filesystem root ", root)
	}
	return &webBackend{root: root}, nil
}

func (b *webBackend) Open(name string) (iofs.File, error) {
	if name == "." {
		return newMemoryFile(nil, &fileInfo{name: ".", mode: iofs.ModeDir | 0o755}), nil
	}
	record, found, err := b.record(name, true)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotExist
	}
	return newMemoryFile(arrayBytes(record.data), record.info()), nil
}

func (b *webBackend) ReadFile(name string) ([]byte, error) {
	data, err := b.readArray(name)
	if err != nil {
		return nil, err
	}
	return arrayBytes(data), nil
}

func (b *webBackend) readArray(name string) (js.Value, error) {
	if name == "." {
		return js.Undefined(), ErrInvalid
	}
	record, found, err := b.record(name, true)
	if err != nil {
		return js.Undefined(), err
	}
	if !found {
		return js.Undefined(), ErrNotExist
	}
	if record.directory {
		return js.Undefined(), ErrInvalid
	}
	return record.data, nil
}

func (b *webBackend) WriteFile(name string, data []byte) error {
	return b.writeArray(name, byteArray(data))
}

func (b *webBackend) writeArray(name string, data js.Value) error {
	db, err := b.database()
	if err != nil {
		return err
	}
	return runTransaction(db, func(transaction *webTransaction) {
		b.ensureDirectories(transaction, path.Dir(name))
		transaction.get(b.key(name), func(value js.Value) error {
			if value.Truthy() && value.Get("directory").Bool() {
				return ErrInvalid
			}
			transaction.store.Call("put", b.recordValue(webRecord{
				path:     name,
				data:     data,
				size:     int64(data.Length()),
				modified: time.Now().UnixMilli(),
			}))
			return nil
		})
	})
}

func (b *webBackend) MkdirAll(name string) error {
	if name == "." {
		return nil
	}
	db, err := b.database()
	if err != nil {
		return err
	}
	return runTransaction(db, func(transaction *webTransaction) {
		b.ensureDirectories(transaction, name)
	})
}

func (b *webBackend) ReadDir(name string) ([]iofs.DirEntry, error) {
	info, err := b.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrInvalid
	}
	records, err := b.records()
	if err != nil {
		return nil, err
	}
	entries := make([]iofs.DirEntry, 0)
	for _, record := range records {
		if record.path == "." || path.Dir(record.path) != name {
			continue
		}
		entries = append(entries, record.info())
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	return entries, nil
}

func (b *webBackend) Stat(name string) (iofs.FileInfo, error) {
	if name == "." {
		return &fileInfo{name: ".", mode: iofs.ModeDir | 0o755}, nil
	}
	record, found, err := b.record(name, false)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotExist
	}
	return record.info(), nil
}

func (b *webBackend) Remove(name string) error {
	db, err := b.database()
	if err != nil {
		return err
	}
	key := b.key(name)
	return runTransaction(db, func(transaction *webTransaction) {
		transaction.get(key, func(value js.Value) error {
			if value.IsUndefined() {
				return ErrNotExist
			}
			if !value.Get("directory").Bool() {
				transaction.store.Call("delete", key)
				return nil
			}
			transaction.onResult(transaction.store.Call("count", descendants(key)), func(value js.Value) error {
				if value.Int() != 0 {
					return ErrNotEmpty
				}
				transaction.store.Call("delete", key)
				return nil
			})
			return nil
		})
	})
}

func (b *webBackend) RemoveAll(name string) error {
	db, err := b.database()
	if err != nil {
		return err
	}
	return runTransaction(db, func(transaction *webTransaction) {
		if name == "." && b.root == "." {
			transaction.store.Call("clear")
			return
		}
		key := b.key(name)
		transaction.store.Call("delete", key)
		transaction.store.Call("delete", descendants(key))
	})
}

func (b *webBackend) Rename(oldName, newName string) error {
	db, err := b.database()
	if err != nil {
		return err
	}
	oldKey, newKey := b.key(oldName), b.key(newName)
	return runTransaction(db, func(transaction *webTransaction) {
		transaction.get(newKey, func(value js.Value) error {
			if !value.IsUndefined() {
				return ErrExist
			}
			return nil
		})
		b.ensureDirectories(transaction, path.Dir(newName))
		transaction.get(oldKey, func(value js.Value) error {
			if value.IsUndefined() {
				return ErrNotExist
			}
			directory := value.Get("directory").Bool()
			transaction.move(value, oldKey, newKey)
			if directory {
				transaction.onResult(transaction.store.Call("getAll", descendants(oldKey)), func(values js.Value) error {
					for i := range values.Length() {
						record := values.Index(i)
						key := record.Get("path").String()
						transaction.move(record, key, newKey+strings.TrimPrefix(key, oldKey))
					}
					return nil
				})
			}
			return nil
		})
	})
}

func (b *webBackend) database() (js.Value, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.db.Truthy() {
		return b.db, nil
	}
	indexedDB := js.Global().Get("indexedDB")
	if !indexedDB.Truthy() {
		return js.Undefined(), errors.New("IndexedDB is unavailable")
	}
	request := indexedDB.Call("open", indexedDBName, indexedDBVersion)
	upgrade := js.FuncOf(func(this js.Value, args []js.Value) any {
		database := request.Get("result")
		if !database.Get("objectStoreNames").Call("contains", indexedDBStore).Bool() {
			options := js.Global().Get("Object").New()
			options.Set("keyPath", "path")
			database.Call("createObjectStore", indexedDBStore, options)
		}
		return nil
	})
	request.Set("onupgradeneeded", upgrade)
	value, err := awaitRequest(request)
	upgrade.Release()
	if err != nil {
		return js.Undefined(), err
	}
	b.db = value
	return b.db, nil
}

func (b *webBackend) record(name string, withData bool) (webRecord, bool, error) {
	db, err := b.database()
	if err != nil {
		return webRecord{}, false, err
	}
	request := db.Call("transaction", indexedDBStore, "readonly").Call("objectStore", indexedDBStore).Call("get", b.key(name))
	value, err := awaitRequest(request)
	if err != nil {
		return webRecord{}, false, err
	}
	if value.IsUndefined() {
		return webRecord{}, false, nil
	}
	return decodeWebRecord(value, withData), true, nil
}

func (b *webBackend) records() ([]webRecord, error) {
	db, err := b.database()
	if err != nil {
		return nil, err
	}
	store := db.Call("transaction", indexedDBStore, "readonly").Call("objectStore", indexedDBStore)
	var request js.Value
	if b.root == "." {
		request = store.Call("getAll")
	} else {
		request = store.Call("getAll", descendants(b.root))
	}
	value, err := awaitRequest(request)
	if err != nil {
		return nil, err
	}
	records := make([]webRecord, 0, value.Length())
	for i := 0; i < value.Length(); i++ {
		record := decodeWebRecord(value.Index(i), false)
		local, ok := b.localPath(record.path)
		if !ok {
			continue
		}
		record.path = local
		records = append(records, record)
	}
	return records, nil
}

func decodeWebRecord(value js.Value, withData bool) webRecord {
	record := webRecord{
		path:      value.Get("path").String(),
		directory: value.Get("directory").Bool(),
		size:      int64(value.Get("size").Float()),
		modified:  int64(value.Get("modified").Float()),
	}
	if withData && !record.directory {
		record.data = value.Get("data")
	}
	return record
}

func (b *webBackend) recordValue(record webRecord) js.Value {
	value := js.Global().Get("Object").New()
	value.Set("path", b.key(record.path))
	value.Set("directory", record.directory)
	value.Set("size", float64(record.size))
	value.Set("modified", float64(record.modified))
	if !record.directory {
		value.Set("data", record.data)
	}
	return value
}

func (b *webBackend) ensureDirectories(transaction *webTransaction, name string) {
	for parent := name; parent != "."; parent = path.Dir(parent) {
		directory := parent
		transaction.get(b.key(directory), func(value js.Value) error {
			if value.IsUndefined() {
				transaction.store.Call("put", b.recordValue(webRecord{
					path:      directory,
					directory: true,
					modified:  time.Now().UnixMilli(),
				}))
			} else if !value.Get("directory").Bool() {
				return ErrInvalid
			}
			return nil
		})
	}
}

func (b *webBackend) key(name string) string {
	if b.root == "." {
		return name
	}
	if name == "." {
		return b.root
	}
	return b.root + "/" + name
}

func (b *webBackend) localPath(key string) (string, bool) {
	if b.root == "." {
		return key, true
	}
	if key == b.root {
		return ".", true
	}
	prefix := b.root + "/"
	if !strings.HasPrefix(key, prefix) {
		return "", false
	}
	return strings.TrimPrefix(key, prefix), true
}

func (r webRecord) info() *fileInfo {
	mode := iofs.FileMode(0o644)
	if r.directory {
		mode = iofs.ModeDir | 0o755
	}
	return &fileInfo{
		name:    path.Base(r.path),
		size:    r.size,
		mode:    mode,
		modTime: time.UnixMilli(r.modified),
	}
}

type jsResult struct {
	value js.Value
	err   error
}

func awaitRequest(request js.Value) (js.Value, error) {
	done := make(chan jsResult, 1)
	success := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- jsResult{value: request.Get("result")}
		return nil
	})
	failure := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- jsResult{err: indexedDBError(request.Get("error"))}
		return nil
	})
	request.Set("onsuccess", success)
	request.Set("onerror", failure)
	result := <-done
	success.Release()
	failure.Release()
	return result.value, result.err
}

func descendants(key string) js.Value {
	return js.Global().Get("IDBKeyRange").Call("bound", key+"/", key+"0", false, true)
}

type webTransaction struct {
	cause     error
	tx        js.Value
	store     js.Value
	callbacks []js.Func
}

func (t *webTransaction) onResult(request js.Value, apply func(js.Value) error) {
	callback := js.FuncOf(func(this js.Value, args []js.Value) any {
		if err := apply(request.Get("result")); err != nil {
			t.cause = err
			t.tx.Call("abort")
		}
		return nil
	})
	t.callbacks = append(t.callbacks, callback)
	request.Set("onsuccess", callback)
}

func (t *webTransaction) get(key string, apply func(js.Value) error) {
	t.onResult(t.store.Call("get", key), apply)
}

func (t *webTransaction) move(record js.Value, oldKey, newKey string) {
	t.store.Call("delete", oldKey)
	record.Set("path", newKey)
	t.store.Call("put", record)
}

func runTransaction(db js.Value, operations func(*webTransaction)) error {
	tx := db.Call("transaction", indexedDBStore, "readwrite")
	transaction := webTransaction{tx: tx, store: tx.Call("objectStore", indexedDBStore)}
	done := make(chan error, 1)
	complete := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- nil
		return nil
	})
	failure := js.FuncOf(func(this js.Value, args []js.Value) any {
		err := transaction.cause
		if err == nil {
			err = indexedDBError(tx.Get("error"))
		}
		done <- err
		return nil
	})
	tx.Set("oncomplete", complete)
	tx.Set("onabort", failure)
	operations(&transaction)
	err := <-done
	complete.Release()
	failure.Release()
	for _, callback := range transaction.callbacks {
		callback.Release()
	}
	return err
}

func indexedDBError(value js.Value) error {
	if !value.Truthy() {
		return errors.New("IndexedDB operation failed")
	}
	switch value.Get("name").String() {
	case "NotFoundError":
		return ErrNotExist
	case "ConstraintError":
		return ErrExist
	case "InvalidStateError":
		return ErrClosed
	default:
		return errors.New(value.Get("message").String())
	}
}
