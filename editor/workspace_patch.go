package editor

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/internal/smallsort"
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
	raw := value.appendJSON(make([]byte, 0, len(data)+1))
	// Commit and staging own canonical formatting; compilation only needs JSON.
	return append(raw, '\n'), nil
}

type documentPatchValue struct {
	object *documentPatchObject
	array  *documentPatchArray
	raw    json.RawMessage
}

// Most expanded objects along a JSON pointer contain just a field or two.
// Keep them inline and index larger objects to bound lookup cost.
type documentPatchObject struct {
	index  map[string]int
	fields []documentPatchField
	inline [2]documentPatchField
}

type documentPatchField struct {
	name  string
	value documentPatchValue
}

func (o *documentPatchObject) field(name string, remove bool) *documentPatchValue {
	i := -1
	if o.index != nil {
		if pos, ok := o.index[name]; ok {
			i = pos
		}
	} else {
		for pos := range o.fields {
			if o.fields[pos].name == name {
				i = pos
				break
			}
		}
	}
	if remove {
		if i >= 0 {
			last := len(o.fields) - 1
			o.fields[i] = o.fields[last]
			if o.index != nil {
				o.index[o.fields[i].name] = i
				delete(o.index, name)
			}
			o.fields = o.fields[:last]
		}
		return nil
	}
	if i < 0 {
		i = len(o.fields)
		if o.fields == nil {
			o.fields = o.inline[:0]
		}
		if i == 8 && o.index == nil {
			o.index = make(map[string]int, i+1)
			for pos := range o.fields {
				o.index[o.fields[pos].name] = pos
			}
		}
		if o.index != nil {
			o.index[name] = i
		}
		o.fields = append(o.fields, documentPatchField{name: name})
	}
	return &o.fields[i].value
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
		value.object = new(documentPatchObject)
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
	value.object = new(documentPatchObject)
	for r.decoder.PeekKind() != '}' {
		name, err := r.decoder.ReadToken()
		if err != nil {
			return err
		}
		field := value.object.field(name.String(), false)
		*field, err = r.child()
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

func (value documentPatchValue) appendJSON(data []byte) []byte {
	if a := value.array; a != nil {
		data = append(data, '[')
		for i, child := range a.values {
			if i != 0 {
				data = append(data, ',')
			}
			data = child.appendJSON(data)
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
	// Serialization consumes the patch tree. No key lookups remain.
	fields := value.object.fields
	smallsort.SortFunc(fields, func(a, b documentPatchField) int { return strings.Compare(a.name, b.name) })
	for i := range fields {
		if i != 0 {
			data = append(data, ',')
		}
		data, _ = jsontext.AppendQuote(data, fields[i].name)
		data = append(data, ':')
		data = fields[i].value.appendJSON(data)
	}
	return append(data, '}')
}

func (a *documentPatchArray) index(key string, add bool) (int, error) {
	index, err := strconv.Atoi(key)
	if add || err == nil && index >= 0 {
		// Reserve the requested prefix once for sparse edits. Bound speculative
		// growth for invalid pointers and let sequential edits grow normally.
		if !add && index >= cap(a.values) && index-len(a.values) >= 8 && index < len(a.reader.raw)/2 {
			a.values = slices.Grow(a.values, min(index+1-len(a.values), 4096))
		}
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
	child := value.object.field(key, !nested && patch.Remove)
	if nested {
		return r.patch(child, tail, patch)
	}
	if child != nil {
		*child = documentPatchValue{raw: patch.Value}
	}
	return nil
}
