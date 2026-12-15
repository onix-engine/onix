//go:build openharmony && cgo

package audio

/*
#cgo LDFLAGS: -lohaudio
#include <ohaudio/native_audiostreambuilder.h>
#include <ohaudio/native_audiorenderer.h>
#include <errno.h>
#include <semaphore.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

// The mixer writes 10 ms blocks. OHAudio can request a different number of
// frames, so retain a partial block between callbacks. Never block the reader.
enum { blockCount = 3 };
typedef struct {
	OH_AudioRenderer *renderer;
	sem_t free, ready;
	int samples, offset, head, tail, started;
	int16_t pcm[];
} OnixAudio;

static int32_t onixReadAudio(OH_AudioRenderer *renderer, void *user, void *buffer, int32_t length) {
	OnixAudio *out = user;
	int16_t *dst = buffer;
	int count = length / sizeof(*dst);
	while (count > 0) {
		if (!out->offset && sem_trywait(&out->ready) != 0) {
			memset(dst, 0, count * sizeof(*dst));
			break;
		}
		int n = out->samples - out->offset;
		if (n > count) n = count;
		memcpy(dst, out->pcm + out->head * out->samples + out->offset, n * sizeof(*dst));
		out->offset += n;
		dst += n;
		count -= n;
		if (out->offset == out->samples) {
			out->offset = 0;
			out->head = (out->head + 1) % blockCount;
			sem_post(&out->free);
		}
	}
	return 0;
}

static int onixOpenAudio(OnixAudio **result, int rate, int channels, int samples) {
	OnixAudio *out = calloc(1, sizeof(*out) + blockCount * samples * sizeof(int16_t));
	if (!out) return -1;
	out->samples = samples;
	if (sem_init(&out->free, 0, blockCount)) { free(out); return -1; }
	if (sem_init(&out->ready, 0, 0)) { sem_destroy(&out->free); free(out); return -1; }
	OH_AudioStreamBuilder *builder = NULL;
	OH_AudioRenderer_Callbacks callbacks = {.OH_AudioRenderer_OnWriteData = onixReadAudio};
	int err = OH_AudioStreamBuilder_Create(&builder, AUDIOSTREAM_TYPE_RENDERER);
	if (!err) err = OH_AudioStreamBuilder_SetSamplingRate(builder, rate);
	if (!err) err = OH_AudioStreamBuilder_SetChannelCount(builder, channels);
	if (!err) err = OH_AudioStreamBuilder_SetSampleFormat(builder, AUDIOSTREAM_SAMPLE_S16LE);
	if (!err) err = OH_AudioStreamBuilder_SetRendererCallback(builder, callbacks, out);
	if (!err) err = OH_AudioStreamBuilder_GenerateRenderer(builder, &out->renderer);
	if (builder) OH_AudioStreamBuilder_Destroy(builder);
	if (err) {
		sem_destroy(&out->ready);
		sem_destroy(&out->free);
		free(out);
		return err;
	}
	*result = out;
	return 0;
}

static int onixWaitAudio(OnixAudio *out) {
	struct timespec deadline;
	clock_gettime(CLOCK_REALTIME, &deadline);
	deadline.tv_sec++;
	while (sem_timedwait(&out->free, &deadline)) {
		if (errno != EINTR) return -1;
	}
	return 0;
}

static int onixWriteAudio(OnixAudio *out, const float *samples) {
	if (onixWaitAudio(out)) return -1;
	int16_t *dst = out->pcm + out->tail * out->samples;
	for (int i = 0; i < out->samples; i++) dst[i] = (int16_t)(samples[i] * 32767);
	out->tail = (out->tail + 1) % blockCount;
	sem_post(&out->ready);
	if (out->started) return 0;
	int err = OH_AudioRenderer_Start(out->renderer);
	out->started = !err;
	return err;
}

static int onixStopAudio(OnixAudio *out, int drain) {
	if (!out->started) return 0;
	if (drain) {
		for (int i = 0; i < blockCount; i++) if (onixWaitAudio(out)) return -1;
		for (int i = 0; i < blockCount; i++) sem_post(&out->free);
	}
	out->started = 0;
	return OH_AudioRenderer_Stop(out->renderer);
}

static int onixCloseAudio(OnixAudio *out, int drain) {
	int err = onixStopAudio(out, drain);
	int released = OH_AudioRenderer_Release(out->renderer);
	if (released) return released;
	sem_destroy(&out->ready);
	sem_destroy(&out->free);
	free(out);
	return err;
}
*/
import "C"

import (
	"errors"
	"strconv"
	"unsafe"
)

type harmonyOutput struct{ stream *C.OnixAudio }

func openNativeOutput() (harmonyOutput, error) {
	var out harmonyOutput
	code := C.onixOpenAudio(&out.stream, outputSampleRate, outputChannels, outputBlockFrames*outputChannels)
	return out, harmonyAudioError(code)
}

func (o harmonyOutput) write(samples []float32) error {
	return harmonyAudioError(C.onixWriteAudio(o.stream, (*C.float)(unsafe.Pointer(&samples[0]))))
}

func (o harmonyOutput) idle() error { return harmonyAudioError(C.onixStopAudio(o.stream, 1)) }

func (o harmonyOutput) close(drain bool) error {
	var wait C.int
	if drain {
		wait = 1
	}
	return harmonyAudioError(C.onixCloseAudio(o.stream, wait))
}

func harmonyAudioError(code C.int) error {
	if code == 0 {
		return nil
	}
	return errors.New("audio: OHAudio result " + strconv.Itoa(int(code)))
}
