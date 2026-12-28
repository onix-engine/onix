package resource

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"testing"
)

func BenchmarkPackageIndex(b *testing.B) {
	for _, count := range []int{19, 4096} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			inputs := make([]PackInput, count)
			for i := range inputs {
				inputs[i] = BytesInput(strconv.Itoa(i), binary.LittleEndian.AppendUint64(nil, uint64(i)))
			}
			var out bytes.Buffer
			packed, err := Pack(&out, inputs)
			if err != nil {
				b.Fatal(err)
			}
			src := newMemorySource(out.Bytes())
			b.ReportAllocs()
			for b.Loop() {
				r, err := NewReader(src, int64(out.Len()), packed.Assets)
				if err != nil {
					b.Fatal(err)
				}
				r.Close()
			}
		})
	}
}
