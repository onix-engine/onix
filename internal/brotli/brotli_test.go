package brotli

import (
	"bytes"
	"io"
	"slices"
	"strconv"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	source := bytes.Repeat([]byte("Onix Brotli codec round trip. "), 3000)
	for _, level := range []int{0, 1, 6, BestCompression} {
		t.Run(strconv.Itoa(level), func(t *testing.T) {
			var compressed bytes.Buffer
			writer := NewWriterLevel(&compressed, level)
			for chunk := range slices.Chunk(source, 4093) {
				if n, err := writer.Write(chunk); err != nil || n != len(chunk) {
					t.Fatalf("Write returned %d, %v for %d bytes", n, err, len(chunk))
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			decoded, err := io.ReadAll(NewReader(&compressed))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(decoded, source) {
				t.Fatalf("decoded %d bytes, want original %d bytes", len(decoded), len(source))
			}
		})
	}
}

func TestReaderMetadataBlock(t *testing.T) {
	// A metadata block containing M, an uncompressed block containing X, and the stream terminator.
	stream := []byte{0x2c, 0x00, 'M', 0x00, 0x00, 0x08, 'X', 0x03}
	got, err := io.ReadAll(NewReader(bytes.NewReader(stream)))
	if err != nil || string(got) != "X" {
		t.Fatalf("ReadAll = %q, %v", got, err)
	}
}

func TestReaderRejectsLargeWindowMarker(t *testing.T) {
	_, err := io.ReadAll(NewReader(bytes.NewReader([]byte{0x11})))
	if err != decodeError(decoderErrorFormatWindowBits) {
		t.Fatalf("unexpected window error: %v", err)
	}
}

func TestFinalUncompressedBlockDirectCopy(t *testing.T) {
	source := make([]byte, 4096)
	for index := range source {
		source[index] = byte(index*37 + 11)
	}
	reader := &Reader{
		br:                       bitReader{input: source, input_len: uint(len(source)), bit_pos_: 64},
		meta_block_remaining_len: len(source),
		is_last_metablock:        1,
		substate_uncompressed:    stateUncompressedNone,
	}
	output := make([]byte, len(source))
	availableOut := uint(len(output))
	nextOut := output
	if result := copyUncompressedBlockToOutput(&availableOut, &nextOut, reader); result != decoderSuccess {
		t.Fatalf("copy result = %d, want success", result)
	}
	if !bytes.Equal(output, source) {
		t.Fatal("direct copy changed uncompressed data")
	}
	if reader.meta_block_remaining_len != 0 || reader.ringbuffer != nil {
		t.Fatalf("reader state after direct copy = remaining %d, ringbuffer %v", reader.meta_block_remaining_len, reader.ringbuffer != nil)
	}
}

func TestH10FindLongestMatchImplementsHasherInterface(t *testing.T) {
	params := encoderParams{lgwin: 10, hasher: hasherParams{num_last_distances_to_check: 4}}
	hasher := &h10{}
	hasher.Initialize(&params)
	hasher.Prepare(false, 0, nil)
	data := bytes.Repeat([]byte("abcd"), 512)
	hasher.StoreRange(data, 1023, 0, 256)
	distances := []int{4, 8, 12, 16}
	result := hasherSearchResult{score: scoreBase + 100}
	hasher.FindLongestMatch(nil, data, 1023, distances, 256, 64, 256, 0, 1023, &result)
	if result.len == 0 || result.distance == 0 {
		t.Fatalf("h10 result = %#v, want a match", result)
	}
}
