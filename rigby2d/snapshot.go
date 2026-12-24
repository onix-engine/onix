package rigby2d

import (
	"cmp"
	"fmt"
	"slices"
)

// Playback holds the settings of one current or queued animation.
type Playback struct {
	Name                     string
	Speed, Alpha, Mix, Delay float32
	Loop                     bool
}

// TrackSnapshot is independent of a player and can be saved by the application.
type TrackSnapshot struct {
	Queue []Playback
	Playback
	Track int
	Time  float64
}

func (e *TrackEntry) playback() Playback {
	return Playback{Name: e.name, Speed: e.Speed, Alpha: e.Alpha, Loop: e.loop, Mix: float32(e.mix), Delay: float32(e.delay)}
}

// SnapshotTracks copies each active track and its queue. A crossfade in
// progress is restored at its destination, as in the Pixi runtime.
func (p *Player) SnapshotTracks() []TrackSnapshot {
	out := make([]TrackSnapshot, len(p.tracks))
	for i, e := range p.tracks {
		s := TrackSnapshot{Track: e.track, Time: e.time, Playback: e.playback()}
		for _, q := range e.queue {
			s.Queue = append(s.Queue, q.playback())
		}
		out[i] = s
	}
	return out
}

func (p *Player) restoreEntry(track int, s Playback) (*TrackEntry, error) {
	if !finite(float64(s.Delay)) || !finite(float64(s.Speed)) || !finite(float64(s.Alpha)) {
		return nil, fmt.Errorf("rigby2d: invalid playback settings on track %d", track)
	}
	e, err := p.entry(track, s.Name, s.Loop, s.Mix)
	if err != nil {
		return nil, err
	}
	e.Speed, e.Alpha, e.delay = s.Speed, s.Alpha, float64(s.Delay)
	return e, nil
}

// RestoreTracks validates the entire snapshot before changing the player.
// Past event keys are not replayed. Physics resumes from the restored pose.
func (p *Player) RestoreTracks(snapshots []TrackSnapshot) error {
	tracks := make([]*TrackEntry, len(snapshots))
	for i, s := range snapshots {
		if !finite(s.Time) {
			return fmt.Errorf("rigby2d: invalid time on track %d", s.Track)
		}
		e, err := p.restoreEntry(s.Track, s.Playback)
		if err != nil {
			return err
		}
		e.time, e.mixTime, e.fresh = s.Time, e.mix, false
		for _, q := range s.Queue {
			queued, err := p.restoreEntry(s.Track, q)
			if err != nil {
				return err
			}
			e.queue = append(e.queue, queued)
		}
		tracks[i] = e
	}
	slices.SortFunc(tracks, func(a, b *TrackEntry) int { return cmp.Compare(a.track, b.track) })
	for i, e := range tracks {
		if i > 0 && tracks[i-1].track == e.track {
			return fmt.Errorf("rigby2d: duplicate track %d", e.track)
		}
	}
	for _, e := range p.tracks {
		p.end(e)
	}
	p.tracks = tracks
	for _, e := range tracks {
		p.notify(Start, e, Event{})
	}
	p.ResetPhysics()
	p.dispatch()
	return nil
}
