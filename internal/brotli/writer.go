package brotli

import (
	"errors"
	"io"
)

const BestCompression = 11

var (
	errEncode       = errors.New("brotli: encode error")
	errWriterClosed = errors.New("brotli: Writer is closed")
)

// NewWriterLevel compresses data written to dst at a quality level from 0 to 11.
// Call Close to finish the stream.
func NewWriterLevel(dst io.Writer, level int) *Writer {
	w := &Writer{dst: dst}
	w.params.quality = min(max(level, 0), BestCompression)
	w.params.lgwin = defaultWindow
	initEncoderDictionary(&w.params.dictionary)
	initDistanceParams(&w.params, 0, 0)
	w.dist_cache_ = [numDistanceShortCodes]int{4, 11, 15, 16}
	copy(w.saved_dist_cache_[:], w.dist_cache_[:])
	return w
}

func (w *Writer) writeChunk(p []byte, finish bool) (int, error) {
	if w.dst == nil {
		return 0, errWriterClosed
	}
	if w.err != nil {
		return 0, w.err
	}

	input := p
	if !encoderCompressStream(w, finish, &input) {
		return len(p) - len(input), errEncode
	}
	return len(p), w.err
}

// Close flushes remaining data to the decorated writer.
func (w *Writer) Close() error {
	// If stream is already closed, it is reported by `writeChunk`.
	_, err := w.writeChunk(nil, true)
	w.dst = nil
	return err
}

// Write buffers or compresses p. Close writes the final block.
func (w *Writer) Write(p []byte) (n int, err error) {
	return w.writeChunk(p, false)
}
