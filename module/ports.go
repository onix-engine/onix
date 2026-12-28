package module

import (
	"errors"
	"reflect"
	"strconv"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/project"
)

// Ports is a mount-time binder. The generated registry only exposes an
// instance's own fields and methods here. Connections retain typed callbacks,
// never the binding maps or another instance's behavior.
type Ports struct {
	owner   *Context
	outputs map[portKey]*portBinding
	inputs  map[portKey]*portBinding
	unused  map[portName]*Context
	checked map[reflect.Type]bool
	err     error
	states  stateGraph
}

type portKey struct {
	owner *Context
	name  string
}

type portName struct {
	name  string
	input bool
}

// An installer can emit before later instances have bound their receivers.
// Reserve the wired names up front so unused outputs never consume capacity.
func (s *Scene) newPorts() *Ports {
	p := &Ports{}
	if len(s.compiled.Connections) == 0 {
		return p
	}
	// A link reserves one slot for each end. Repeated names share the last
	// slot for that endpoint. Installers run only after both maps are built.
	slots := make([]portBinding, len(s.compiled.Connections))
	p.inputs = make(map[portKey]*portBinding, len(slots))
	for i, link := range s.compiled.Connections {
		p.inputs[portKey{s.portOwner(link.Target), link.Input}] = &slots[i]
		if link.Output != project.InputSource {
			if p.outputs == nil {
				p.outputs = make(map[portKey]*portBinding, len(slots)-i)
			}
			p.outputs[portKey{s.portOwner(link.Source), link.Output}] = &slots[i]
		}
	}
	return p
}

type portBinding struct {
	in    inputPort
	out   outputPort
	state bool
}

func (p *Ports) bind(name string, input, valid bool) *portBinding {
	if p.owner == nil || name == "" || !valid {
		p.err = ErrInvalid
		return nil
	}
	ports := p.outputs
	if input {
		ports = p.inputs
	}
	if slot := ports[portKey{p.owner, name}]; slot != nil {
		if input && slot.in != nil || !input && slot.out != nil {
			p.err = ErrInvalid
			return nil
		}
		return slot
	}
	// Each owner binds once. Remember only the last owner of an unused name.
	if p.unused == nil {
		p.unused = make(map[portName]*Context)
	}
	key := portName{name, input}
	if p.unused[key] == p.owner {
		p.err = ErrInvalid
	}
	p.unused[key] = p.owner
	return nil
}

type outputPort interface {
	connect(inputPort) error
}

type inputPort interface {
	disconnect() inputPort
}

type receiver[T any] struct {
	owner   *Context
	receive func(*Context, T) error
	next    inputPort
}

func (r *receiver[T]) disconnect() inputPort {
	next := r.next
	r.receive, r.owner, r.next = nil, nil, nil
	return next
}

// HasInput lets generated bindings skip capturing a method value when this
// instance has no connection to the named receiver.
func (p *Ports) HasInput(name string) bool {
	return p.inputs[portKey{p.owner, name}] != nil
}

// In registers a typed receiver. It is called only while the instance is
// enabled and its own scene is active or being prepared.
func (p *Ports) In[T any](name string, handle func(*Context, T) error) {
	if slot := p.bind(name, true, handle != nil); slot != nil {
		// Keep the disposal chain in the receivers themselves. Delivery order
		// is determined separately by the scene connections.
		slot.in = &receiver[T]{owner: p.owner, receive: handle, next: p.owner.inputs}
		p.owner.inputs = slot.in
	}
}

type receivers[T any] []*receiver[T]

func (list *receivers[T]) connect(port inputPort) error {
	in, ok := port.(*receiver[T])
	if !ok {
		return ErrType
	}
	*list = append(*list, in)
	return nil
}

func (list receivers[T]) send(value T) error {
	var err error
	for _, in := range list {
		if in.owner != nil && in.owner.acceptsEvent(notificationEvent) {
			err = joinError(err, in.receive(in.owner, value))
		}
	}
	return err
}

// Out publishes discrete events. One connected emission consumes one queue
// entry even with multiple subscribers. Receivers borrow an immutable payload.
// A successful Emit transfers an output lease even if no one is listening.
type Out[T any] struct {
	source *Context
	port   *eventOutput[T]
}

type eventOutput[T any] struct {
	store    *store[T]
	callback queuedCallback
	targets  receivers[T]
}

func (p *Ports) Out[T any](name string, output *Out[T]) {
	slot := p.bind(name, false, output != nil && output.source == nil)
	if p.err != nil {
		return
	}
	output.source = p.owner
	if slot == nil {
		return
	}
	o := &eventOutput[T]{store: p.owner.runtime.typedStore[T]()}
	o.callback.handle = o.deliver
	output.port = o
	slot.out = &o.targets
}

func (o *eventOutput[T]) deliver(_ *Context, bank uint8, index int) error {
	return o.targets.send(o.store.values[bank][index])
}

func (o Out[T]) Emit(value T) error {
	c := o.source
	if c == nil {
		return ErrInvalid
	}
	if !c.Alive() {
		return ErrDisposed
	}
	if !c.scene.running() {
		return ErrUnavailable
	}
	if o.port == nil {
		releasePayload(value)
		return nil
	}
	return c.runtime.enqueue(o.port.store, value, envelope{kind: portEvent, source: c, callback: &o.port.callback})
}

// State publishes the latest comparable snapshot at the current structural
// boundary. Equal writes are ignored. Multiple writes before delivery coalesce.
type State[T comparable] struct {
	source *Context
	port   *stateOutput[T]
}

type stateOutput[T comparable] struct {
	value, published T
	change           stateChange
	targets          receivers[T]
	valid            bool
}

type stateChange struct {
	source            *Context
	publish           func() error
	queued, delivered bool
}

var ErrStateCycle = errors.New("module: state already published at this boundary")

// Comparable constraints also admit interfaces containing slices or maps.
// Check each distinct struct once per scene binding, even when many nested
// fields or instances use it. The cache dies with the binder.
func (p *Ports) validStateType(t reflect.Type) bool {
	for t.Kind() == reflect.Array {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Interface:
		return false
	case reflect.Struct:
		if p.checked[t] {
			return true
		}
		if t == reflect.TypeFor[RenderOutputHandle]() || t == reflect.TypeFor[TextRenderResult]() {
			return false
		}
		for i := range t.NumField() {
			if !p.validStateType(t.Field(i).Type) {
				return false
			}
		}
		if p.checked == nil {
			p.checked = make(map[reflect.Type]bool)
		}
		p.checked[t] = true
	}
	return true
}

func (p *Ports) State[T comparable](name string, output *State[T]) {
	slot := p.bind(name, false, output != nil && output.source == nil)
	if p.err != nil {
		return
	}
	if !p.validStateType(reflect.TypeFor[T]()) {
		p.err = ErrType
		return
	}
	output.source = p.owner
	if slot == nil {
		return
	}
	o := &stateOutput[T]{}
	o.change.source = p.owner
	o.change.publish = o.deliver
	output.port = o
	slot.out, slot.state = &o.targets, true
	p.owner.runtime.stateOps = &statePorts
	p.states.addPublisher(p.owner)
}

func (o *stateOutput[T]) deliver() error {
	if !o.change.source.acceptsEvent(notificationEvent) || o.valid && o.value == o.published {
		return nil
	}
	err := o.targets.send(o.value)
	if err == nil {
		o.published = o.value
	}
	o.valid = err == nil
	return err
}

func (s State[T]) Set(value T) error {
	c := s.source
	if c == nil {
		return ErrInvalid
	}
	if !c.Alive() {
		return ErrDisposed
	}
	if !c.scene.running() {
		return ErrUnavailable
	}
	o := s.port
	if o == nil {
		return nil
	}
	if o.change.queued {
		if o.change.delivered && o.value != value {
			return ErrStateCycle
		}
		o.value = value
		return nil
	}
	if o.valid && o.published == value {
		return nil
	}
	o.value = value
	r := c.runtime
	o.change.queued = true
	r.changes = append(r.changes, &o.change)
	if !r.busy && !r.loading {
		if r.options.Wake != nil {
			r.options.Wake()
		}
		return r.flushStructural()
	}
	return nil
}

func (s *Scene) portOwner(index int32) *Context {
	if index == -1 {
		return &s.context
	}
	if index < 0 || int(index) >= len(s.modules) {
		return nil
	}
	return &s.modules[index]
}

func (p *Ports) connect(s *Scene, link project.CompiledConnection) error {
	if p == nil {
		return ErrUnavailable
	}
	target := s.portOwner(link.Target)
	input := p.inputs[portKey{target, link.Input}]
	if input == nil || input.in == nil {
		return ErrUnavailable
	}
	if link.Source == -1 && link.Output == project.InputSource {
		return s.inputs.connect(input.in)
	}
	source := s.portOwner(link.Source)
	slot := p.outputs[portKey{source, link.Output}]
	if slot == nil || slot.out == nil {
		return ErrUnavailable
	}
	if slot.state {
		s.runtime.stateOps.link(&p.states, source, target)
	}
	return slot.out.connect(input.in)
}

func (s *Scene) connectPorts() error {
	p := s.binding
	s.binding = nil
	for i, link := range s.compiled.Connections {
		if err := p.connect(s, link); err != nil {
			return errutil.Wrap(string(s.ID())+": connections["+strconv.Itoa(i)+"] "+link.Output+" -> "+link.Input+": ", err)
		}
	}
	if p != nil && len(p.states.nodes) != 0 {
		s.runtime.stateOps.order(&p.states)
	}
	return nil
}
