package wav

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"

	"github.com/onix-engine/onix/audio"
	"github.com/onix-engine/onix/internal/errutil"
)

const (
	wavFormatPCM   = 1
	wavFormatFloat = 3
)

type wavHeader struct {
	format     uint16
	channels   int
	sampleRate int
	blockAlign int
	bits       int
}

type Decoder struct{}

func (Decoder) SupportsAudioFormat(format audio.Format) bool { return format == audio.FormatWAV }

func (Decoder) DecodeAudio(source audio.Source, format audio.Format, stream bool) (*audio.Clip, error) {
	if stream {
		return nil, errors.Join(errors.New("audio: streaming format "+strconv.Quote(string(format))+" is not supported"), source.Close())
	}
	return audio.DecodeClip(format, source, decode)
}

func decode(data []byte) (audio.DecodedAudio, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return audio.DecodedAudio{}, errors.New("invalid RIFF/WAVE header")
	}
	var header wavHeader
	var pcm []byte
	for offset := 12; offset+8 <= len(data); {
		size := int(binary.LittleEndian.Uint32(data[offset+4:]))
		start := offset + 8
		end := start + size
		if size < 0 || end < start || end > len(data) {
			return audio.DecodedAudio{}, errors.New("invalid " + strconv.Quote(string(data[offset:offset+4])) + " chunk size " + strconv.Itoa(size))
		}
		switch string(data[offset : offset+4]) {
		case "fmt ":
			if err := header.parse(data[start:end]); err != nil {
				return audio.DecodedAudio{}, err
			}
		case "data":
			pcm = data[start:end]
		}
		offset = end + size%2
	}
	if header.sampleRate == 0 {
		return audio.DecodedAudio{}, errors.New("missing fmt chunk")
	}
	if len(pcm) == 0 {
		return audio.DecodedAudio{}, errors.New("missing data chunk")
	}
	if len(pcm)%header.blockAlign != 0 {
		return audio.DecodedAudio{}, errors.New("PCM size " + strconv.Itoa(len(pcm)) + " is not aligned to " + strconv.Itoa(header.blockAlign) + " bytes")
	}

	bytesPerChannel := header.bits / 8
	frames := len(pcm) / header.blockAlign
	samples := make([]float32, 0, frames*header.channels)
	for frame := range frames {
		base := frame * header.blockAlign
		for channel := range header.channels {
			offset := base + channel*bytesPerChannel
			sample, err := header.sample(pcm[offset : offset+bytesPerChannel])
			if err != nil {
				return audio.DecodedAudio{}, err
			}
			samples = append(samples, sample)
		}
	}
	return audio.DecodedAudio{
		Samples:    samples,
		SampleRate: header.sampleRate,
		Channels:   header.channels,
	}, nil
}

func (h *wavHeader) parse(data []byte) error {
	if len(data) < 16 {
		return errutil.Int("invalid fmt chunk size ", len(data))
	}
	h.format = binary.LittleEndian.Uint16(data)
	h.channels = int(binary.LittleEndian.Uint16(data[2:]))
	h.sampleRate = int(binary.LittleEndian.Uint32(data[4:]))
	h.blockAlign = int(binary.LittleEndian.Uint16(data[12:]))
	h.bits = int(binary.LittleEndian.Uint16(data[14:]))
	if h.channels < 1 || h.channels > audio.OutputChannels {
		return errutil.Int("unsupported channel count ", h.channels)
	}
	if h.sampleRate <= 0 || h.blockAlign <= 0 || h.bits%8 != 0 {
		return errors.New("invalid WAV format: rate=" + strconv.Itoa(h.sampleRate) + " align=" + strconv.Itoa(h.blockAlign) + " bits=" + strconv.Itoa(h.bits))
	}
	if h.blockAlign < h.channels*h.bits/8 {
		return errutil.Int("invalid block alignment ", h.blockAlign)
	}
	switch h.format {
	case wavFormatPCM:
		if h.bits != 8 && h.bits != 16 && h.bits != 24 && h.bits != 32 {
			return errutil.Int("unsupported PCM bit depth ", h.bits)
		}
	case wavFormatFloat:
		if h.bits != 32 && h.bits != 64 {
			return errutil.Int("unsupported float bit depth ", h.bits)
		}
	default:
		return errors.New("unsupported WAV encoding " + strconv.FormatUint(uint64(h.format), 10))
	}
	return nil
}

func (h wavHeader) sample(data []byte) (float32, error) {
	if h.format == wavFormatFloat {
		if h.bits == 32 {
			return math.Float32frombits(binary.LittleEndian.Uint32(data)), nil
		}
		return float32(math.Float64frombits(binary.LittleEndian.Uint64(data))), nil
	}
	switch h.bits {
	case 8:
		return float32(int(data[0])-128) / 128, nil
	case 16:
		return audio.NormalizeSigned(int16(binary.LittleEndian.Uint16(data)), 16), nil
	case 24:
		value := int32(data[0]) | int32(data[1])<<8 | int32(data[2])<<16
		if value&0x800000 != 0 {
			value |= ^int32(0xffffff)
		}
		return audio.NormalizeSigned(value, 24), nil
	case 32:
		return audio.NormalizeSigned(int32(binary.LittleEndian.Uint32(data)), 32), nil
	default:
		return 0, errutil.Int("unsupported PCM bit depth ", h.bits)
	}
}
