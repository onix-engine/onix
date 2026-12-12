package typedbin

import (
	"bytes"
	"errors"
	"math"
	"math/bits"
	"reflect"
	"strconv"
)

// The uvarint 1<<32 cannot be the first absolute uint32. It introduces a
// slice of signed varint differences starting from zero. Fixed arrays, such
// as skin joints, always store absolute values.
const uint32DeltaPrefix = "\x80\x80\x80\x80\x10"

func (e *valueEncoder) encodeUint32Slice(values []uint32) {
	start := len(e.data)
	e.data = append(e.data, uint32DeltaPrefix...)
	var absoluteBytes int64
	var previous int64
	for _, value := range values {
		e.appendVarint(int64(value) - previous)
		previous = int64(value)
		absoluteBytes += int64((bits.Len32(value|1) + 6) / 7)
	}
	if int64(len(e.data)-start) >= absoluteBytes {
		e.data = e.data[:start]
		e.encodeUint32s(values)
	}
}

func (d *valueDecoder) decodeUint32Slice(values []uint32, typeOf reflect.Type) error {
	if !bytes.HasPrefix(d.data, []byte(uint32DeltaPrefix)) {
		return d.decodeUint32s(values, typeOf)
	}
	d.data = d.data[len(uint32DeltaPrefix):]
	var previous int64
	for index := range values {
		delta, err := d.takeVarint()
		if err != nil {
			return atIndex(index, err)
		}
		if delta < -previous || delta > math.MaxUint32-previous {
			return atIndex(index, errors.New("typedbin: delta "+strconv.FormatInt(int64(delta), 10)+" from "+strconv.FormatInt(int64(previous), 10)+" overflows "+typeOf.String()))
		}
		previous += delta
		values[index] = uint32(previous)
	}
	return nil
}

// Model indices and skin joints use varints. Encode the block directly to avoid
// reflect.Value operations for each scalar.
func (e *valueEncoder) encodeUint32s(values []uint32) {
	for _, value := range values {
		e.appendUvarint(uint64(value))
	}
}

func (d *valueDecoder) decodeUint32s(values []uint32, typeOf reflect.Type) error {
	for index := range values {
		value, err := d.takeUvarint()
		if err != nil {
			return atIndex(index, err)
		}
		if value > uint64(^uint32(0)) {
			return atIndex(index, errors.New("typedbin: "+strconv.FormatUint(value, 10)+" overflows "+typeOf.String()))
		}
		values[index] = uint32(value)
	}
	return nil
}
