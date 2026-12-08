package font

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestParseAndRasterizeCFF2DefaultInstance(t *testing.T) {
	for _, name := range []string{"private vsindex", "charstring vsindex"} {
		t.Run(name, func(t *testing.T) {
			table := buildTestCFF2Table(name == "charstring vsindex")
			face, err := Parse(buildTestOTF("CFF2", table))
			if err != nil {
				t.Fatal(err)
			}
			defer face.Close()
			id := face.GlyphIndex('A')
			if id != 1 {
				t.Fatalf("glyph index = %d, want 1", id)
			}
			outline, err := face.Outline(id)
			if err != nil {
				t.Fatal(err)
			}
			want := Bounds{XMin: 100, YMin: 100, XMax: 150, YMax: 150}
			if len(outline.Contours) != 1 || outline.Bounds != want {
				t.Fatalf("default outline bounds = %+v, want %+v", outline.Bounds, want)
			}
			bitmap, err := face.RasterizeGlyph(id, 64)
			if err != nil || bitmap == nil || bitmap.Image == nil || bytes.Count(bitmap.Image.Pix, []byte{0}) == len(bitmap.Image.Pix) {
				t.Fatalf("CFF2 glyph has no raster coverage: %v", err)
			}
		})
	}
}

func buildTestCFF2Table(charStringVSIndex bool) []byte {
	const topSize = 13
	const variationOffset = 5 + topSize + 4
	variations := []byte{
		0, 40, // VariationStore length
		0, 1, 0, 0, 0, 16, 0, 2, // ItemVariationStore header
		0, 0, 0, 26, 0, 0, 0, 32, // offsets to two ItemVariationData blocks
		0, 1, 0, 1, 0, 0, 0x40, 0, 0x40, 0, // one weight region, inactive at the default
		0, 0, 0, 0, 0, 0, // index 0 has no regions
		0, 0, 0, 1, 0, 1, 0, 0, // index 1 refers to the weight region
	}
	charString := []byte{
		239, 239, 159, 179, 141, cff2CharStringBlend, 21, // blend and move to (100,100)
		32, 10, // call local subroutine 0
	}
	private := []byte{140, cff2DictVSIndex, 143, cffOpSubrs}
	if charStringVSIndex {
		private[0] = 139
		charString = append([]byte{140, cff2CharStringVSIndex}, charString...)
	}
	charStrings := buildTestCFF2Index(nil, charString)
	charStringsOffset := variationOffset + len(variations)
	fdArrayOffset := charStringsOffset + len(charStrings)
	privateOffset := fdArrayOffset + 12 // one five-byte FontDICT
	fdArray := buildTestCFF2Index([]byte{143, 28, byte(privateOffset >> 8), byte(privateOffset), cffOpPrivate})
	subrs := buildTestCFF2Index([]byte{189, 139, 5, 139, 189, 5, 89, 139, 5})

	header := []byte{2, 0, 5, 0, topSize}
	topDict := []byte{
		28, byte(charStringsOffset >> 8), byte(charStringsOffset), cffOpCharStrings,
		28, byte(fdArrayOffset >> 8), byte(fdArrayOffset), 12, 36,
		28, 0, variationOffset, cff2OpVariationStore,
	}
	return bytes.Join([][]byte{header, topDict, buildTestCFF2Index(), variations, charStrings, fdArray, private, subrs}, nil)
}

func buildTestCFF2Index(objects ...[]byte) []byte {
	index := buildCFFIndex(objects)
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(objects))), index[2:]...)
}
