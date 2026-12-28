package module

// Only Ports.State references this table. Applications that bind only events
// and inputs can drop both graph construction and ordered publication.
type stateOperations struct {
	link    func(*stateGraph, *Context, *Context)
	order   func(*stateGraph)
	publish func(*Runtime) error
}

var statePorts = stateOperations{
	link:    (*stateGraph).link,
	order:   (*stateGraph).order,
	publish: (*Runtime).publishStates,
}

// A state receiver may set any of its own outputs before the same boundary
// completes. Order publishers once when connecting the scene. Ordinary events
// cross a batch boundary and never contribute to these dependencies.
type stateGraph struct {
	nodes []stateNode
	edges []stateEdge
	stack []*stateNode
	next  uint32
}

type stateNode struct {
	owner                   *Context
	first, index, low, rank uint32
	active                  bool
}

type stateEdge struct {
	source, next uint32
}

func (g *stateGraph) addPublisher(c *Context) {
	if c.stateRank == 0 {
		g.nodes = append(g.nodes, stateNode{owner: c})
		// During binding stateRank is a one-based index. Once ordered it is
		// the only part of the graph retained by the instance.
		c.stateRank = uint32(len(g.nodes))
	}
}

func (g *stateGraph) link(source, target *Context) {
	if target.stateRank == 0 || source == target {
		return
	}
	to := &g.nodes[target.stateRank-1]
	g.edges = append(g.edges, stateEdge{source.stateRank - 1, to.first})
	to.first = uint32(len(g.edges))
}

func (g *stateGraph) order() {
	for i := range g.nodes {
		n := &g.nodes[i]
		if n.first == 0 {
			n.owner.stateRank = 0
		} else if n.index == 0 {
			g.visit(n)
		}
	}
}

// Tarjan's algorithm visits upstream components first. A feedback group gets
// one rank so its members retain first-write order and the runtime cycle check.
func (g *stateGraph) visit(n *stateNode) {
	g.next++
	n.index, n.low, n.active = g.next, g.next, true
	base := len(g.stack)
	g.stack = append(g.stack, n)
	for i := n.first; i != 0; {
		edge := g.edges[i-1]
		i = edge.next
		parent := &g.nodes[edge.source]
		if parent.index == 0 {
			g.visit(parent)
			n.low = min(n.low, parent.low)
		} else if parent.active {
			n.low = min(n.low, parent.index)
		}
		if !parent.active {
			n.rank = max(n.rank, parent.rank+1)
		}
	}
	if n.low != n.index {
		return
	}
	group := g.stack[base:]
	for _, member := range group {
		n.rank = max(n.rank, member.rank)
	}
	for _, member := range group {
		member.active = false
		member.rank, member.owner.stateRank = n.rank, n.rank
	}
	g.stack = g.stack[:base]
}

func (r *Runtime) flushStates() error {
	if len(r.changes) == 0 {
		return nil
	}
	return r.stateOps.publish(r)
}

func (r *Runtime) publishStates() error {
	previous := r.busy
	r.busy = true
	var result error
	// Use the append-only change list directly for independent states and
	// single chains. When ranks compete, keep only dirty outputs in the heap.
	for i := 0; i < len(r.changes) || len(r.readyStates) != 0; {
		var change *stateChange
		if len(r.readyStates) == 0 && (i+1 == len(r.changes) || r.changes[i].source.stateRank == 0) {
			change = r.changes[i]
			i++
		} else {
			for ; i < len(r.changes); i++ {
				rank := r.changes[i].source.stateRank
				r.readyStates.Push(uint64(rank)<<32 | uint64(i))
			}
			change = r.changes[uint32(r.readyStates.Pop())]
		}
		change.delivered = true
		result = joinError(result, change.publish())
	}
	r.busy = previous
	r.clearChanges()
	return result
}

func (d *dispatchState) clearChanges() {
	for i, change := range d.changes {
		change.queued, change.delivered = false, false
		d.changes[i] = nil
	}
	d.changes = d.changes[:0]
}
