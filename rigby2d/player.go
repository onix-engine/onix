package rigby2d

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// Event includes the defaults of its event definition, overridden by the key.
// Audio is a path for the application to resolve.
type Event struct {
	Name, String, Audio          string
	Time, Float, Volume, Balance float64
	Int, Loop                    int
}

type EventKind string

const (
	Start    EventKind = "start"
	End      EventKind = "end"
	Complete EventKind = "complete"
	KeyEvent EventKind = "event"
)

type Notification struct {
	Kind      EventKind
	Animation string
	Event     Event
	Track     int
}

// TrackEntry is a playing or queued animation. Alpha and Speed are mutable.
type TrackEntry struct {
	anim                      *animation
	previous                  *TrackEntry
	name                      string
	queue                     []*TrackEntry
	track                     int
	time, mixTime, mix, delay float64
	Speed, Alpha              float32
	loop, fresh               bool
}

func (e *TrackEntry) Name() string      { return e.name }
func (e *TrackEntry) Time() float32     { return float32(e.time) }
func (e *TrackEntry) Duration() float32 { return float32(e.anim.duration) }
func (e *TrackEntry) Complete() bool    { return !e.loop && e.time >= e.anim.duration }
func (e *TrackEntry) Looping() bool     { return e.loop }

type slotPose struct {
	name  string
	color values
	frame int
}

// Player holds one instance's tracks, pose and reusable geometry workspace.
// Use a separate player for each independently animated character.
type Player struct {
	boundsCache   map[animationKey]bounds
	resource      *Resource
	OnEvent       func(Notification)
	skin          string
	tracks        []*TrackEntry
	local         []transform
	world         []Affine
	slots         []slotPose
	order         []int
	deform        []float64
	deformed      []bool
	states        []constraintState
	path          []pathCurve
	notifications []Notification
	geometry      workspace
	Speed, Alpha  float32
	notifying     bool
}

func NewPlayer(r *Resource) *Player {
	p := &Player{resource: r, skin: "default", Speed: 1, Alpha: 1,
		local: make([]transform, len(r.setup)), world: make([]Affine, len(r.setup)),
		slots: make([]slotPose, len(r.slotData)), states: make([]constraintState, len(r.constraints)),
		deform: make([]float64, r.deformSize), deformed: make([]bool, r.deformSize)}
	p.pose(0)
	return p
}
func (p *Player) Resource() *Resource { return p.resource }
func (p *Player) Skin() string        { return p.skin }
func (p *Player) SetSkin(name string) error {
	if name == "" {
		name = "default"
	}
	if p.resource.skins[name] == nil {
		return fmt.Errorf("rigby2d: unknown skin %q", name)
	}
	p.skin = name
	p.pose(0)
	return nil
}

func (p *Player) index(track int) int {
	return sort.Search(len(p.tracks), func(i int) bool { return p.tracks[i].track >= track })
}

// Track returns nil for an empty track.
func (p *Player) Track(track int) *TrackEntry {
	i := p.index(track)
	if i < len(p.tracks) && p.tracks[i].track == track {
		return p.tracks[i]
	}
	return nil
}

func (p *Player) SetAnimation(name string, loop bool) error {
	_, err := p.Play(0, name, loop, 0)
	return err
}
func (p *Player) AnimationDuration() float32 {
	if e := p.Track(0); e != nil {
		return e.Duration()
	}
	return 0
}

// AnimationTime is elapsed time on the base track, including completed loops.
func (p *Player) AnimationTime() float32 {
	if e := p.Track(0); e != nil {
		return e.Time()
	}
	return 0
}
func (p *Player) AnimationComplete() bool { e := p.Track(0); return e != nil && e.Complete() }

func (p *Player) entry(track int, name string, loop bool, mix float32) (*TrackEntry, error) {
	a := p.resource.animations[name]
	if a == nil {
		return nil, fmt.Errorf("rigby2d: unknown animation %q", name)
	}
	if track < 0 || mix < 0 || !finite(float64(mix)) {
		return nil, fmt.Errorf("rigby2d: invalid track or mix")
	}
	return &TrackEntry{track: track, name: name, anim: a, loop: loop, mix: float64(mix), fresh: true, Alpha: 1, Speed: 1}, nil
}

// Play starts an animation immediately. Higher tracks override only keyed
// properties. Mix is the time in seconds to fade from the old entry.
func (p *Player) Play(track int, name string, loop bool, mix float32) (*TrackEntry, error) {
	e, err := p.entry(track, name, loop, mix)
	if err != nil {
		return nil, err
	}
	i := p.index(track)
	if i < len(p.tracks) && p.tracks[i].track == track {
		old := p.tracks[i]
		for _, q := range old.queue {
			p.notify(End, q, Event{})
		}
		old.queue = nil
		p.replace(i, e)
	} else {
		p.tracks = slices.Insert(p.tracks, i, e)
		p.notify(Start, e, Event{})
	}
	p.pose(0)
	p.dispatch()
	return e, nil
}

// Queue schedules the next animation. Delay is relative to the previous
// entry's start. A negative delay starts the mix just before its end.
func (p *Player) Queue(track int, name string, loop bool, mix, delay float32) (*TrackEntry, error) {
	current := p.Track(track)
	if current == nil {
		return p.Play(track, name, loop, mix)
	}
	e, err := p.entry(track, name, loop, mix)
	if err != nil {
		return nil, err
	}
	if !finite(float64(delay)) {
		return nil, fmt.Errorf("rigby2d: invalid queue delay")
	}
	e.delay = float64(delay)
	current.queue = append(current.queue, e)
	return e, nil
}

func (p *Player) replace(i int, e *TrackEntry) {
	old := p.tracks[i]
	if old.previous != nil {
		p.notify(End, old.previous, Event{})
		old.previous = nil
	}
	if e.mix > 0 {
		e.previous = old
	} else {
		p.notify(End, old, Event{})
	}
	p.tracks[i] = e
	p.notify(Start, e, Event{})
}
func (p *Player) end(e *TrackEntry) {
	if e.previous != nil {
		p.notify(End, e.previous, Event{})
	}
	p.notify(End, e, Event{})
	for _, q := range e.queue {
		p.notify(End, q, Event{})
	}
}
func (p *Player) ClearTrack(track int) {
	if e := p.Track(track); e != nil {
		p.end(e)
		i := p.index(track)
		p.tracks = slices.Delete(p.tracks, i, i+1)
		p.pose(0)
		p.dispatch()
	}
}
func (p *Player) Stop() {
	for _, e := range p.tracks {
		p.end(e)
	}
	clear(p.tracks)
	p.tracks = p.tracks[:0]
	p.ResetPhysics()
	p.dispatch()
}
func (p *Player) ResetPhysics() {
	for i := range p.states {
		p.states[i].sim = simulation{}
	}
	p.pose(0)
}

// Seek sets the elapsed time without firing past events or advancing queues.
func (p *Player) Seek(track int, seconds float32) error {
	e := p.Track(track)
	if e == nil || !finite(float64(seconds)) {
		return fmt.Errorf("rigby2d: invalid seek on track %d", track)
	}
	e.time = float64(seconds)
	e.fresh = false
	p.ResetPhysics()
	return nil
}

func (p *Player) notify(kind EventKind, e *TrackEntry, event Event) {
	if p.OnEvent != nil {
		p.notifications = append(p.notifications, Notification{kind, e.name, event, e.track})
	}
}

// Dispatch after posing so a callback may safely replace a track.
func (p *Player) dispatch() {
	if p.notifying || len(p.notifications) == 0 {
		return
	}
	p.notifying = true
	for i := 0; i < len(p.notifications) && p.OnEvent != nil; i++ {
		p.OnEvent(p.notifications[i])
	}
	clear(p.notifications)
	p.notifications = p.notifications[:0]
	p.notifying = false
}

func (p *Player) fire(e *TrackEntry, from float64) {
	if p.OnEvent == nil || e.time < from {
		return
	}
	d := e.anim.duration
	first, last := 0, 0
	if e.loop && d > 0 {
		first = int(math.Floor(max(0., from) / d))
		last = int(math.Floor(e.time / d))
	}
	for loop := first; loop <= last; loop++ {
		start := float64(loop) * d
		for _, k := range e.anim.events {
			if start+k.Time > from && start+k.Time <= e.time {
				k.Loop = loop
				p.notify(KeyEvent, e, k)
			}
		}
		if loop < last || (!e.loop || d == 0) && from < d && e.time >= d {
			p.notify(Complete, e, Event{Loop: loop})
		}
	}
}

func (p *Player) advance(e *TrackEntry, dt float64) {
	step := dt * float64(e.Speed)
	if !finite(step) {
		return
	}
	from := e.time
	if e.fresh {
		from = -1
		e.fresh = false
	}
	e.time += step
	e.mixTime += step
	p.fire(e, from)
	if prev := e.previous; prev != nil {
		p.advance(prev, dt)
		if e.mixTime >= e.mix {
			p.notify(End, prev, Event{})
			e.previous = nil
		}
	}
}

// Update advances all tracks and evaluates the current pose. Delta is in seconds.
func (p *Player) Update(delta float32) {
	dt := float64(delta) * float64(p.Speed)
	if !finite(dt) {
		return
	}
	for i, e := range p.tracks {
		p.advance(e, dt)
		for len(e.queue) > 0 {
			next := e.queue[0]
			start := next.delay
			if start < 0 {
				start = max(0, e.anim.duration-next.mix)
			}
			if e.time < start {
				break
			}
			e.queue[0] = nil
			next.queue, e.queue = e.queue[1:], nil
			next.time = e.time - start
			next.mixTime = next.time
			next.fresh = false
			p.replace(i, next)
			p.fire(next, -1)
			if next.previous != nil && next.mixTime >= next.mix {
				p.notify(End, next.previous, Event{})
				next.previous = nil
			}
			e = next
		}
	}
	p.pose(dt)
	p.dispatch()
}

func (p *Player) applyEntry(e *TrackEntry, alpha float64) {
	t, d := e.time, e.anim.duration
	if e.loop && d > 0 {
		t = mod(t, d)
	} else {
		t = min(t, d)
	}
	if finite(alpha) {
		p.apply(e.anim, t, alpha, false)
	}
}

func (p *Player) pose(dt float64) {
	r := p.resource
	copy(p.local, r.setup)
	p.order = nil
	clear(p.deformed)
	for i := range r.slotData {
		s := &r.slotData[i]
		p.slots[i] = slotPose{s.attachment, s.color, -1}
	}
	for i := range r.constraints {
		c := &r.constraints[i]
		p.states[i].v, p.states[i].flags = c.setup, c.flags
	}
	for _, e := range p.tracks {
		alpha := float64(e.Alpha)
		if prev := e.previous; prev != nil {
			weight := float64(prev.Alpha)
			if e.track != 0 {
				weight *= alpha
			}
			p.applyEntry(prev, weight)
			alpha *= clamp(e.mixTime / e.mix)
		}
		p.applyEntry(e, alpha)
	}
	p.computeWorld()
	p.solve(dt)
}

// Playing reports whether advancing time can change any animation track.
func (p *Player) Playing() bool {
	if p.Speed == 0 {
		return false
	}
	for _, e := range p.tracks {
		speed := e.Speed * p.Speed
		if speed == 0 {
			continue
		}
		if speed > 0 && (e.previous != nil || len(e.queue) > 0) {
			return true
		}
		if e.anim.duration > 0 && (e.loop || speed > 0 && !e.Complete() || speed < 0 && e.time > 0) {
			return true
		}
	}
	return false
}
