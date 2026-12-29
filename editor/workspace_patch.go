package editor

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type DocumentPatch struct {
	Pointer string
	Value   json.RawMessage
	Remove  bool
}

// PatchDocuments applies a form containing scene and definition edits as one
// validated transaction. Each history entry still records the owning files.
func (w *WorkspaceDocument) PatchDocuments(label string, patches map[DocumentID][]DocumentPatch) error {
	ids := make([]DocumentID, 0, len(patches))
	for id := range patches {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	command := workspaceCommand{Label: label, Edits: make([]documentEdit, 0, len(ids))}
	for _, id := range ids {
		state := w.states[id]
		if state == nil || state.data == nil {
			return fmt.Errorf("unknown document %q", id)
		}
		data, err := applyDocumentPatches(state.data, patches[id])
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		command.Edits = append(command.Edits, documentEdit{Target: id, After: data})
	}
	return w.commit(command)
}

func applyDocumentPatches(data []byte, patches []DocumentPatch) ([]byte, error) {
	if len(patches) == 0 {
		return data, nil
	}
	// Nested arrays are validated by ReadValue and replacements by json.Valid.
	// Only an original root array can have an unchecked, unread tail.
	if patches[0].Pointer != "" && jsontext.Value(data).Kind() == '[' && !json.Valid(data) {
		return nil, fmt.Errorf("invalid document array")
	}
	// Expand only edited containers, preserving untouched JSON and number bytes.
	value := documentPatchValue{raw: data}
	var reader documentPatchReader
	for _, patch := range patches {
		if patch.Pointer == "" {
			if patch.Remove || !json.Valid(patch.Value) {
				return nil, fmt.Errorf("invalid document replacement")
			}
			value = documentPatchValue{raw: patch.Value}
			continue
		}
		if !strings.HasPrefix(patch.Pointer, "/") {
			return nil, fmt.Errorf("invalid JSON pointer %q", patch.Pointer)
		}
		if !patch.Remove && !json.Valid(patch.Value) {
			return nil, fmt.Errorf("%s: invalid JSON value", patch.Pointer)
		}
		if err := reader.patch(&value, patch.Pointer[1:], patch); err != nil {
			return nil, fmt.Errorf("%s: %w", patch.Pointer, err)
		}
	}
	if value.raw != nil {
		return value.raw, nil
	}
	var keys [16]string
	raw := value.appendJSON(make([]byte, 0, len(data)), keys[:0])
	// Commit and staging own canonical formatting; compilation only needs JSON.
	return append(raw, '\n'), nil
}

type documentPatchValue struct {
	object map[string]documentPatchValue
	array  *documentPatchArray
	raw    json.RawMessage
}

// Keep the unread tail intact. Deletions shift only the decoded prefix.
type documentPatchArray struct {
	values []documentPatchValue
	reader documentPatchReader
}

type documentPatchReader struct {
	decoder jsontext.Decoder
	raw     []byte
	buffer  bytes.Buffer
}

func (r *documentPatchReader) open(raw []byte) error {
	r.raw = raw
	r.buffer = *bytes.NewBuffer(raw)
	r.decoder.Reset(&r.buffer, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	_, err := r.decoder.ReadToken()
	return err
}

func (r *documentPatchReader) child() (documentPatchValue, error) {
	child, err := r.decoder.ReadValue()
	if err != nil {
		return documentPatchValue{}, err
	}
	// ReadValue expires on the next read. Keep a span of the immutable
	// document instead, so untouched siblings need no copies.
	offset := int(r.decoder.InputOffset())
	return documentPatchValue{raw: r.raw[offset-len(child) : offset]}, nil
}

func (r *documentPatchReader) expand(value *documentPatchValue) error {
	if value.object != nil || value.array != nil {
		return nil
	}
	raw := bytes.Trim(value.raw, " \t\r\n")
	value.raw = nil
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		value.object = make(map[string]documentPatchValue)
		return nil
	}
	if raw[0] == '[' {
		value.array = new(documentPatchArray)
		return value.array.reader.open(raw)
	}
	if raw[0] != '{' {
		return fmt.Errorf("expected JSON object or array")
	}
	if err := r.open(raw); err != nil {
		return err
	}
	value.object = make(map[string]documentPatchValue)
	for r.decoder.PeekKind() != '}' {
		name, err := r.decoder.ReadToken()
		if err != nil {
			return err
		}
		key := name.String()
		value.object[key], err = r.child()
		if err != nil {
			return err
		}
	}
	if _, err := r.decoder.ReadToken(); err != nil {
		return err
	}
	if int(r.decoder.InputOffset()) != len(raw) {
		return fmt.Errorf("expected one JSON value")
	}
	return nil
}

func (value documentPatchValue) appendJSON(data []byte, scratch []string) []byte {
	if a := value.array; a != nil {
		data = append(data, '[')
		for i, child := range a.values {
			if i != 0 {
				data = append(data, ',')
			}
			data = child.appendJSON(data, scratch)
		}
		tail := a.reader.raw[a.reader.decoder.InputOffset():]
		if len(a.values) == 0 {
			tail = bytes.TrimPrefix(bytes.TrimSpace(tail), []byte(","))
		}
		return append(data, tail...)
	}
	if value.raw != nil {
		return append(data, value.raw...)
	}
	data = append(data, '{')
	// Children borrow the unused tail, keeping the parent keys intact.
	keys := slices.Grow(scratch, len(value.object))
	for key := range value.object {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for i, key := range keys {
		if i != 0 {
			data = append(data, ',')
		}
		data, _ = jsontext.AppendQuote(data, key)
		data = append(data, ':')
		data = value.object[key].appendJSON(data, keys[len(keys):])
	}
	return append(data, '}')
}

func (a *documentPatchArray) index(key string, add bool) (int, error) {
	index, err := strconv.Atoi(key)
	if add || err == nil && index >= 0 {
		for (add || len(a.values) <= index) && a.reader.decoder.PeekKind() != ']' {
			child, err := a.reader.child()
			if err != nil {
				return 0, err
			}
			a.values = append(a.values, child)
		}
		if add {
			a.values = append(a.values, documentPatchValue{})
			return len(a.values) - 1, nil
		}
		if index < len(a.values) {
			return index, nil
		}
	}
	return 0, fmt.Errorf("array index %q is out of range", key)
}

func (r *documentPatchReader) patch(value *documentPatchValue, pointer string, patch DocumentPatch) error {
	if err := r.expand(value); err != nil {
		return err
	}
	key, tail, nested := strings.Cut(pointer, "/")
	key = strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~")
	if a := value.array; a != nil {
		index, err := a.index(key, key == "-" && !nested && !patch.Remove)
		if err != nil {
			return err
		}
		if nested {
			return r.patch(&a.values[index], tail, patch)
		}
		if patch.Remove {
			a.values = slices.Delete(a.values, index, index+1)
		} else {
			a.values[index] = documentPatchValue{raw: patch.Value}
		}
		return nil
	}
	if nested {
		child := value.object[key]
		if err := r.patch(&child, tail, patch); err != nil {
			return err
		}
		value.object[key] = child
	} else if patch.Remove {
		delete(value.object, key)
	} else {
		value.object[key] = documentPatchValue{raw: patch.Value}
	}
	return nil
}
