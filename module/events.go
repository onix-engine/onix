package module

import (
	"errors"
	"reflect"
)

var (
	ErrInvalid        = errors.New("module: invalid argument")
	ErrDisposed       = errors.New("module: instance disposed")
	ErrBusy           = errors.New("module: structural operation requires a tick boundary")
	ErrQueueFull      = errors.New("module: event queue capacity reached")
	ErrPendingFull    = errors.New("module: pending request capacity reached")
	ErrCommandFull    = errors.New("module: structural command capacity reached")
	ErrType           = errors.New("module: protocol type mismatch")
	ErrOwnership      = errors.New("module: entity belongs to another instance")
	ErrReadOnly       = errors.New("module: slot does not allow external writes")
	ErrTimeout        = errors.New("module: request timed out")
	ErrCanceled       = errors.New("module: request canceled")
	ErrAlreadyReplied = errors.New("module: request already replied")
	ErrUnavailable    = errors.New("module: request receiver unavailable")
	ErrStaleRevision  = errors.New("module: request slot revision changed")
)

type Tick struct {
	Number uint64
	Delta  float32
}

// SceneTarget addresses the sender's scene. All other targets are instance IDs
// in that scene. Receivers need no declaration or subscription.
const SceneTarget = ""
const InputTopic = "input"

// Message is borrowed for the duration of OnMessage. Payloads remain typed in
// preallocated buffers. Use Value, RequestValue or ResultValue to inspect them.
type Message struct {
	Err      error
	Topic    string
	From     string
	envelope envelope
	ID       RequestID
	delivery uint64
}

func (m Message) valid() bool {
	return m.delivery != 0 && m.envelope.target != nil && m.envelope.target.delivery == m.delivery
}

func (m Message) IsRequest() bool { return m.envelope.kind == requestEvent }
func (m Message) IsReply() bool   { return m.envelope.kind == replyEvent }

func (m Message) Value[T any]() (T, bool) {
	s, ok := m.envelope.store.(*store[T])
	if !ok || !m.valid() || m.Err != nil {
		var zero T
		return zero, false
	}
	return s.values[m.envelope.buffer][m.envelope.value], true
}

type valueStore interface {
	forward(*Runtime, envelope) error
	reset(uint8)
}

type store[T any] struct {
	retain func(T) (T, error)
	values [4][]T
}

// Match the declared payload type, even if T is an interface. Both buffered
// and unconnected outputs transfer the same kinds of leases on success.
func releasePayload[T any](value T) {
	switch owned := any(&value).(type) {
	case *RenderOutputHandle:
		_ = owned.Release()
	case *TextRenderResult:
		_ = owned.Output.Release()
	}
}

func newStore[T any](capacity int) *store[T] {
	return &store[T]{values: [4][]T{make([]T, 0, capacity), make([]T, 0, capacity)}}
}
func (s *store[T]) reset(buffer uint8) {
	if s.retain != nil {
		for _, v := range s.values[buffer] {
			releasePayload(v)
		}
	}
	clear(s.values[buffer])
	s.values[buffer] = s.values[buffer][:0]
}
func (e envelope) deliver(err error) error {
	c := e.target
	if c.message == nil {
		return nil
	}
	c.runtime.nextDelivery++
	if c.runtime.nextDelivery == 0 {
		panic("module: delivery identity exhausted")
	}
	previous := c.delivery
	c.delivery = c.runtime.nextDelivery
	defer func() { c.delivery = previous }()
	return c.message(Message{Topic: e.topic, From: e.source.name, ID: e.id, Err: err, envelope: e, delivery: c.delivery})
}
func (s *store[T]) forward(r *Runtime, e envelope) error {
	if !r.hasQueueSpace() {
		return ErrQueueFull
	}
	value := s.values[e.buffer][e.value]
	if s.retain != nil {
		var err error
		value, err = s.retain(value)
		if err != nil {
			return err
		}
	}
	r.appendPayload(r.typedStore[T](), value, e)
	return nil
}

// BindEmitter reserves typed buffers during Install. Emit sends to the scene;
// EmitTo addresses any scene module without a declared receive port.
type Emitter[T any] struct {
	context *Context
	store   *store[T]
	topic   string
}

func (r *Runtime) typedStore[T any]() *store[T] {
	key := reflect.TypeFor[T]()
	if s, ok := r.typedStores[key]; ok {
		return s.(*store[T])
	}
	s := newStore[T](r.options.PayloadCapacity)
	r.registerStore(key, s)
	return s
}

func (r *Runtime) registerStore(key reflect.Type, s valueStore) {
	// Lease policy belongs to the Go payload type, independently of slot aliases.
	switch owned := s.(type) {
	case *store[RenderOutputHandle]:
		owned.retain = RenderOutputHandle.Retain
	case *store[TextRenderResult]:
		owned.retain = func(v TextRenderResult) (TextRenderResult, error) {
			var err error
			v.Output, err = v.Output.Retain()
			return v, err
		}
	}
	r.typedStores[key] = s
	// The batch can also contain the engine's SceneSwitchResult store.
	reserveUsedBuffers(&r.usedStores, min(len(r.typedStores), r.options.EventCapacity+1))
}
func (c *Context) BindEmitter[T any](topic string) (Emitter[T], error) {
	if !c.Alive() {
		return Emitter[T]{}, ErrDisposed
	}
	if topic == "" {
		return Emitter[T]{}, ErrInvalid
	}
	return Emitter[T]{context: c, topic: topic, store: c.runtime.typedStore[T]()}, nil
}
func (e Emitter[T]) Emit(value T) error { return e.EmitTo(SceneTarget, value) }
func (e Emitter[T]) EmitTo(target string, value T) error {
	receiver, err := e.context.destination(target)
	if err != nil {
		return err
	}
	return e.context.runtime.enqueue(e.store, value, envelope{kind: notificationEvent, source: e.context, target: receiver, topic: e.topic})
}

// Send is convenient for occasional messages. BindEmitter avoids even the type
// lookup on frequently used send paths.
func (c *Context) Send[T any](target, topic string, value T) error {
	e, err := c.BindEmitter[T](topic)
	if err != nil {
		return err
	}
	return e.EmitTo(target, value)
}

func (c *Context) destination(target string) (*Context, error) {
	if !c.Alive() {
		return nil, ErrDisposed
	}
	if !c.scene.running() {
		return nil, ErrUnavailable
	}
	receiver := &c.scene.context
	if target != SceneTarget {
		i, ok := c.scene.instances[target]
		if !ok {
			return nil, ErrUnavailable
		}
		receiver = &c.scene.modules[i]
	}
	if !receiver.running() {
		return nil, ErrUnavailable
	}
	return receiver, nil
}

// Forward preserves the sender and payload. Scenes relay to modules within the
// current delivery; module relays enter the next batch. Sends always enqueue.
// Requests have one destination per delivery.
func (c *Context) Forward(target string, m Message) error { return c.ForwardAs(target, m.Topic, m) }

func (c *Context) ForwardAs(target, topic string, m Message) error {
	if !c.Alive() {
		return ErrDisposed
	}
	if c.delivery == 0 || c.delivery != m.delivery || m.IsReply() || topic == "" {
		return ErrInvalid
	}
	receiver, err := c.destination(target)
	if err != nil {
		return err
	}
	e := m.envelope
	e.target = receiver
	e.topic = topic
	if e.kind == switchEvent {
		e.kind = notificationEvent
	}
	var pending *pendingRequest
	if m.IsRequest() {
		pending = c.runtime.lookupPending(e.pending, e.id)
		if pending == nil || pending.target != c || pending.replied || pending.failure != nil || pending.forwardedDelivery == m.delivery {
			return ErrCanceled
		}
	}
	if c.definition == nil && receiver != c {
		if pending != nil {
			pending.target = receiver
			pending.forwardedDelivery = m.delivery
		}
		if !receiver.enabled {
			return nil
		}
		return e.deliver(nil)
	}
	if err = e.store.forward(c.runtime, e); err != nil {
		return err
	}
	if pending != nil {
		pending.target = receiver
		pending.forwardedDelivery = m.delivery
	}
	return nil
}

func (r *Runtime) enqueue[T any](s *store[T], value T, e envelope) error {
	if !r.hasQueueSpace() {
		return ErrQueueFull
	}
	r.appendPayload(s, value, e)
	return nil
}

func (r *Runtime) appendPayload[T any](s *store[T], value T, e envelope) {
	r.storePayload(s, value, e)
	if r.options.Wake != nil {
		r.options.Wake()
	}
}

func (r *Runtime) storePayload[T any](s *store[T], value T, e envelope) {
	e.buffer = r.buffer()
	if s.values[e.buffer] == nil {
		s.values[e.buffer] = make([]T, 0, r.options.PayloadCapacity)
	}
	e.value = len(s.values[e.buffer])
	e.store = s
	s.values[e.buffer] = append(s.values[e.buffer], value)
	if e.value == 0 {
		r.usedStores[e.buffer] = append(r.usedStores[e.buffer], s)
	}
	r.queues[r.write] = append(r.queues[r.write], e)
}

type eventKind uint8

const (
	notificationEvent eventKind = iota
	requestEvent
	replyEvent
	slotEvent
	slotChangeEvent
	portEvent
	switchEvent
)

type queuedCallback struct {
	handle func(*Context, uint8, int) error
	queued bool
}

type envelope struct {
	store          valueStore
	source, target *Context
	callback       *queuedCallback
	slotBuffer     *slotBuffer
	topic          string
	id             RequestID
	pending        int
	value          int
	slotIndex      uint32
	buffer         uint8
	kind           eventKind
}
