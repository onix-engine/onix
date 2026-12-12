// Package projectaudio provides an opt-in audio resource feature for project
// bundles. Importing it is the link boundary for audio decoders and playback
// backends; the project core itself has no audio dependency.
package projectaudio

import (
	"errors"
	"strconv"

	"github.com/onix-engine/onix/audio"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/project"
)

const resourceKind = "audio"

// Feature loads audio manifest entries with a statically selected decoder.
type Feature[D audio.Decoder] struct{}

func (Feature[D]) ConfigureResources(context project.ResourceLoadContext, entries project.ResourceEntries) error {
	var decoder D
	for _, entry := range entries.Audio {
		if entry.ID == "" || entry.Path == "" {
			return errors.New("resources.json audio entry requires id and path")
		}
		path, err := project.NormalizeResourcePath(entry.Path)
		if err != nil {
			return errutil.Wrap("audio "+strconv.Quote(entry.ID)+" path: ", err)
		}
		entry.Path = path
		format, err := audio.FormatFromPath(path)
		if err != nil {
			return errutil.Wrap("audio "+strconv.Quote(entry.ID)+": ", err)
		}
		entry := entry
		if err := context.RegisterNamedResource(resourceKind, entry.ID, project.ResourceRegistration[*audio.Clip]{
			Load: func() (*audio.Clip, error) {
				source, err := context.OpenBlob(entry.Path)
				if err != nil {
					return nil, errutil.Wrap("open "+entry.Path+": ", err)
				}
				return decoder.DecodeAudio(source, format, entry.Stream)
			},
			Dispose: (*audio.Clip).Close,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Clip returns an audio resource installed by Feature.
func Clip(resources *project.Resources, id string) (*audio.Clip, error) {
	return resources.LoadNamedResource[*audio.Clip](resourceKind, id)
}
