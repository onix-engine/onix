package typedbin

import (
	"reflect"
	"strconv"
	"unsafe"

	"github.com/onix-engine/onix/internal/errutil"
)

// MapDecoder consumes an encoded map and reports whether the type matched.
// Passing the cursor by value keeps the outer decoder on the stack.
type MapDecoder func(valueDecoder, reflect.Value, int) (remaining []byte, matched bool, err error)

var dynamicMaps = []MapDecoder{decodeReflectMap}

// Map decodes a concrete map using Go's typed assignment and write barrier.
func Map[K comparable, V any](d valueDecoder, dst reflect.Value, length int) ([]byte, bool, error) {
	if dst.Type() != reflect.TypeFor[map[K]V]() {
		return nil, false, nil
	}
	values := make(map[K]V, length)
	*(*map[K]V)(unsafe.Pointer(dst.UnsafeAddr())) = values
	if length == 0 {
		return d.data, true, nil
	}
	var key K
	var item V
	k, v := reflect.ValueOf(&key).Elem(), reflect.ValueOf(&item).Elem()
	for index := range length {
		if err := d.decodePair(index, k, v); err != nil {
			return nil, true, err
		}
		values[key] = item
	}
	return d.data, true, nil
}

func decodeReflectMap(d valueDecoder, dst reflect.Value, length int) ([]byte, bool, error) {
	typ := dst.Type()
	dst.Set(reflect.MakeMapWithSize(typ, length))
	if length == 0 {
		return d.data, true, nil
	}
	key := reflect.New(typ.Key()).Elem()
	item := reflect.New(typ.Elem()).Elem()
	for index := range length {
		if err := d.decodePair(index, key, item); err != nil {
			return nil, true, err
		}
		dst.SetMapIndex(key, item)
	}
	return d.data, true, nil
}

func (d *valueDecoder) decodePair(index int, key, item reflect.Value) error {
	if index != 0 {
		key.SetZero()
		item.SetZero()
	}
	if err := d.decode(key, key.Type()); err != nil {
		return errutil.Wrap("typedbin: decode map key "+strconv.Itoa(index)+": ", err)
	}
	if err := d.decode(item, item.Type()); err != nil {
		return atIndex(index, err)
	}
	return nil
}
