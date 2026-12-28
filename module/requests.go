package module

type RequestID uint64

type Result[T any] struct {
	// Output leases in Value are borrowed until the callback returns. Retain or
	// install them in a slot to keep them. Reply transfers its lease to the queue
	// only on success; on error the provider still owns it.
	Value T
	Err   error
	ID    RequestID
}
type RequestOptions struct {
	Revision SlotRevision
	// Zero selects the Runtime default; timeouts count fixed logic ticks.
	TimeoutTicks uint64
}

func (m Message) RequestValue[Q, R any]() (Request[Q, R], bool) {
	if !m.IsRequest() {
		return Request[Q, R]{}, false
	}
	value, ok := m.Value[Q]()
	e := m.envelope
	if !ok {
		return Request[Q, R]{}, false
	}
	r := e.target.runtime
	pending := r.lookupPending(e.pending, e.id)
	if pending == nil {
		return Request[Q, R]{}, false
	}
	response, ok := pending.response.(*store[R])
	if !ok {
		return Request[Q, R]{}, false
	}
	return Request[Q, R]{ID: m.ID, Value: value, runtime: r, pending: e.pending, response: response}, true
}

func (m Message) ResultValue[T any]() (Result[T], bool) {
	if !m.IsReply() || !m.valid() {
		return Result[T]{}, false
	}
	s, ok := m.envelope.store.(*store[T])
	if !ok {
		return Result[T]{}, false
	}
	if m.Err != nil {
		return Result[T]{ID: m.ID, Err: m.Err}, true
	}
	return Result[T]{ID: m.ID, Value: s.values[m.envelope.buffer][m.envelope.value]}, true
}

type Requester[Q, R any] struct {
	context  *Context
	request  *store[Q]
	response *store[R]
	topic    string
}

func (c *Context) BindRequester[Q, R any](topic string) (Requester[Q, R], error) {
	if !c.Alive() {
		return Requester[Q, R]{}, ErrDisposed
	}
	if topic == "" {
		return Requester[Q, R]{}, ErrInvalid
	}
	return Requester[Q, R]{context: c, topic: topic, request: c.runtime.typedStore[Q](), response: c.runtime.typedStore[R]()}, nil
}
func (p Requester[Q, R]) Send(value Q, options RequestOptions) (RequestID, error) {
	return p.SendTo(SceneTarget, value, options)
}

func (p Requester[Q, R]) SendTo(target string, value Q, options RequestOptions) (RequestID, error) {
	e, err := p.context.reserveRequest(target, p.topic, p.response, options)
	if err != nil {
		return 0, err
	}
	p.context.runtime.appendPayload(p.request, value, e)
	return e.id, nil
}

func (c *Context) reserveRequest(target, topic string, response valueStore, options RequestOptions) (envelope, error) {
	if !c.Alive() {
		return envelope{}, ErrDisposed
	}
	if !c.scene.running() {
		return envelope{}, ErrUnavailable
	}
	r := c.runtime
	if !r.hasQueueSpace() {
		return envelope{}, ErrQueueFull
	}
	receiver, err := c.destination(target)
	if err != nil {
		return envelope{}, err
	}
	if r.pending == nil {
		r.pending = make([]pendingRequest, r.options.RequestCapacity)
		r.freePending = make([]int, len(r.pending))
		for i := range r.freePending {
			r.freePending[i] = len(r.pending) - 1 - i
		}
	}
	if len(r.freePending) == 0 {
		return envelope{}, ErrPendingFull
	}
	if options.Revision.context != nil && options.Revision.context != c {
		return envelope{}, ErrOwnership
	}
	timeout := options.TimeoutTicks
	if timeout == 0 {
		timeout = r.options.TimeoutTicks
	}
	if timeout > ^uint64(0)-r.tick {
		return envelope{}, ErrInvalid
	}
	index := r.freePending[len(r.freePending)-1]
	r.freePending = r.freePending[:len(r.freePending)-1]
	if r.nextRequest >= RequestID((^uint64(0)-uint64(index))/uint64(len(r.pending))) {
		panic("module: request identity exhausted")
	}
	r.nextRequest++
	node := &r.pending[index]
	// The remainder identifies the slot and the sequence prevents identity reuse.
	id := r.nextRequest*RequestID(len(r.pending)) + RequestID(index)
	*node = pendingRequest{id: id, source: c, target: receiver, topic: topic, response: response, deadline: r.tick + timeout, revision: options.Revision, previous: r.pendingLast, next: -1}
	if r.pendingLast >= 0 {
		r.pending[r.pendingLast].next = index
	} else {
		r.pendingFirst = index
	}
	r.pendingLast = index
	return envelope{kind: requestEvent, source: c, target: receiver, topic: topic, id: id, pending: index}, nil
}

func (p Requester[Q, R]) Cancel(id RequestID) error {
	if !p.context.Alive() {
		return ErrDisposed
	}
	return p.context.runtime.cancel(id, p.context)
}

// Request carries an opaque reply address, never the requester's Context/entity.
// Retaining it for deferred work is safe; Reply validates its identity again.
type Request[Q, R any] struct {
	Value    Q
	runtime  *Runtime
	response *store[R]
	ID       RequestID
	pending  int
}

func (q Request[Q, R]) Reply(c *Context, value R) error {
	p, err := q.runtime.pendingReply(c, q.pending, q.ID)
	if err != nil {
		return err
	}
	if err := q.runtime.enqueue(q.response, value, envelope{kind: replyEvent, source: c, target: p.source, topic: p.topic, id: q.ID, pending: q.pending}); err != nil {
		return err
	}
	p.replied = true
	return nil
}

// Fail reports a service failure through Result, with the same reply-address
// validation as Reply. The callback is delivered at the next batch boundary.
func (q Request[Q, R]) Fail(c *Context, err error) error {
	if err == nil {
		return ErrInvalid
	}
	p, validationErr := q.runtime.pendingReply(c, q.pending, q.ID)
	if validationErr != nil {
		return validationErr
	}
	p.failure = err
	p.failureTick = q.runtime.tick + 1
	return nil
}

func (r *Runtime) pendingReply(c *Context, index int, id RequestID) (*pendingRequest, error) {
	if !c.Alive() || c.runtime != r {
		return nil, ErrCanceled
	}
	p := r.lookupPending(index, id)
	if p == nil || p.failure != nil || !p.source.Alive() {
		return nil, ErrCanceled
	}
	if p.target != c {
		return nil, ErrOwnership
	}
	if p.replied {
		return nil, ErrAlreadyReplied
	}
	if r.tick >= p.deadline {
		return nil, ErrTimeout
	}
	return p, nil
}

type requestTable struct {
	freePending  []int
	pending      []pendingRequest
	pendingFirst int
	pendingLast  int
}

type pendingRequest struct {
	failure           error
	response          valueStore
	source            *Context
	target            *Context
	topic             string
	revision          SlotRevision
	id                RequestID
	deadline          uint64
	failureTick       uint64
	forwardedDelivery uint64
	previous, next    int
	replied           bool
}

func (r *requestTable) lookupPending(index int, id RequestID) *pendingRequest {
	if index < 0 || index >= len(r.pending) || r.pending[index].id != id || id == 0 {
		return nil
	}
	return &r.pending[index]
}

func (r *Runtime) Cancel(id RequestID) error {
	return r.cancel(id, nil)
}

func (r *Runtime) cancel(id RequestID, source *Context) error {
	if id == 0 || len(r.pending) == 0 {
		return ErrCanceled
	}
	p := r.lookupPending(int(id%RequestID(len(r.pending))), id)
	if p == nil {
		return ErrCanceled
	}
	if source != nil && p.source != source {
		return ErrOwnership
	}
	if p.failure != nil {
		return ErrCanceled
	}
	p.failure = ErrCanceled
	p.failureTick = r.tick + 1
	if r.options.Wake != nil {
		r.options.Wake()
	}
	return nil
}

func (r *requestTable) releasePending(index int) {
	p := &r.pending[index]
	if p.previous >= 0 {
		r.pending[p.previous].next = p.next
	} else {
		r.pendingFirst = p.next
	}
	if p.next >= 0 {
		r.pending[p.next].previous = p.previous
	} else {
		r.pendingLast = p.previous
	}
	*p = pendingRequest{}
	r.freePending = append(r.freePending, index)
}

func (r *requestTable) clearPending() {
	for r.pendingFirst >= 0 {
		r.releasePending(r.pendingFirst)
	}
}

func (r *Runtime) Pending() int { return len(r.pending) - len(r.freePending) }

func (r *Runtime) pruneDisposed() {
	if !r.disposedDirty {
		return
	}
	for index := r.pendingFirst; index >= 0; {
		p := &r.pending[index]
		next := p.next
		if !p.source.live {
			r.releasePending(index)
		} else if !p.target.live && !p.replied {
			p.failure = ErrCanceled
			p.failureTick = r.tick + 1
		}
		index = next
	}
	r.disposedDirty = false
}

func (r *Runtime) expireRequests() error {
	var result error
	// The intrusive list preserves request issuance order without scanning free slots.
	for index := r.pendingFirst; index >= 0; {
		p := &r.pending[index]
		next := p.next
		if !p.source.Alive() {
			r.releasePending(index)
		} else {
			if p.failure == nil && !p.replied && r.tick >= p.deadline {
				p.failure = ErrTimeout
				p.failureTick = r.tick
			}
			if p.failure != nil && p.failureTick <= r.tick {
				e := envelope{kind: replyEvent, source: p.target, target: p.source, topic: p.topic, id: p.id, store: p.response}
				failure := p.failure
				r.releasePending(index)
				result = joinError(result, e.deliver(failure))
			}
		}
		index = next
	}

	return result
}
