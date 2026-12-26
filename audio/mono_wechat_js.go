//go:build wechat

package audio

import (
	"errors"
	"syscall/js"
	"unsafe"

	"github.com/onix-engine/onix/internal/framestats"
)

// PrepareMonoPlayer uploads mono PCM at OutputSampleRate to WeChat WebAudio.
// Call the returned function once per frame until it returns a player or error.
// Leave samples unchanged until then. Discard the function to cancel preparation.
func PrepareMonoPlayer(samples []float32) func() (*Player, error) {
	const chunk = 32768
	var context, buffer, bytes, floats js.Value
	offset := 0
	return func() (player *Player, err error) {
		if offset >= len(samples) {
			return nil, errors.New("audio: no mono samples remaining")
		}
		start := framestats.StartUpload()
		defer framestats.EndUpload(start)
		defer func() {
			if cause := recover(); cause != nil {
				if failure, ok := cause.(js.Error); ok {
					err = failure
					return
				}
				panic(cause)
			}
		}()
		if offset == 0 {
			context, err = webAudioContextForPlayback(nil)
			if err != nil {
				return nil, err
			}
			buffer = context.Call("createBuffer", 1, len(samples), outputSampleRate)
			if !buffer.Truthy() || buffer.Get("copyToChannel").Type() != js.TypeFunction {
				return nil, errors.New("audio: WebAudio buffer upload unavailable")
			}
			floats = js.Global().Get("Float32Array").New(min(chunk, len(samples)))
			bytes = js.Global().Get("Uint8Array").New(floats.Get("buffer"))
		}
		count := min(chunk, len(samples)-offset)
		js.CopyBytesToJS(bytes, unsafe.Slice((*byte)(unsafe.Pointer(&samples[offset])), count*bytesPerSample))
		if count < chunk && offset != 0 {
			floats = floats.Call("subarray", 0, count)
		}
		buffer.Call("copyToChannel", floats, 0, offset)
		offset += count
		if offset < len(samples) {
			return nil, nil
		}
		duration := framesDuration(offset)
		p := &webPlayer{buffer: buffer, duration: duration.Seconds(), volume: 1}
		p.attachBuffer(context)
		samples = nil
		return &Player{platform: p, clip: &Clip{format: FormatWAV, length: int64(offset) * BytesPerFrame, duration: duration}}, nil
	}
}
