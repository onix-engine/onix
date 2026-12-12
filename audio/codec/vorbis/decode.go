package vorbis

import (
	"bytes"
	"errors"
	"strconv"

	"github.com/jfreymuth/oggvorbis"
	"github.com/onix-engine/onix/audio"
)

type Decoder struct{}

func (Decoder) SupportsAudioFormat(format audio.Format) bool { return format == audio.FormatOGG }

func (Decoder) DecodeAudio(source audio.Source, format audio.Format, stream bool) (*audio.Clip, error) {
	if stream {
		return nil, errors.Join(errors.New("audio: streaming format "+strconv.Quote(string(format))+" is not supported"), source.Close())
	}
	return audio.DecodeClip(format, source, decode)
}

func decode(data []byte) (audio.DecodedAudio, error) {
	samples, format, err := oggvorbis.ReadAll(bytes.NewReader(data))
	if err != nil {
		return audio.DecodedAudio{}, err
	}
	if format == nil {
		return audio.DecodedAudio{}, errors.New("missing Vorbis format")
	}
	return audio.DecodedAudio{
		Samples:    samples,
		SampleRate: format.SampleRate,
		Channels:   format.Channels,
	}, nil
}
