package module

import (
	"slices"
	"testing"
)

func TestTypedStateOrdersDependentSnapshotsBeforePublication(t *testing.T) {
	compiled, _ := compileFixture(t, map[string]string{
		"resources/scenes/main.json": `{"modules":[
			{"id":"sink","mod":"logic"},
			{"id":"final","mod":"logic"},
			{"id":"middle","mod":"logic"},
			{"id":"source","mod":"logic"}],
			"connections":[
				{"from":"final.Value","to":"sink.Read"},
				{"from":"middle.Value","to":"final.Read"},
				{"from":"source.Value","to":"middle.Read"},
				{"from":"sink.Next","to":"source.Read"}
			]}`,
		"logic/mod.json": `{"space":"none","behavior":"Mod"}`, "logic/mod.go": "",
	})
	var got, calls, n int
	var registry Registry
	must(t, registry.RegisterMod("logic", func() portProbe { return portProbe{} }, Lifecycle[portProbe]{
		Ports: func(p *Ports, m *portProbe) {
			p.State("Value", &m.state)
			p.Out("Next", &m.event)
			p.In("Read", func(c *Context, value int) error {
				if c.Name() == "sink" {
					got, calls = value, calls+1
					return nil
				}
				return m.state.Set(value + 1)
			})
		},
		Install: func(c *Context, m *portProbe) error {
			switch c.Name() {
			case "final":
				return m.state.Set(-1)
			case "source":
				return m.state.Set(1)
			}
			return nil
		},
		Update: func(c *Context, m *portProbe, _ Tick) error {
			switch c.Name() {
			case "final":
				return m.state.Set(-1)
			case "source":
				return m.state.Set(n)
			}
			return nil
		},
	}))
	r := newFixture(t, compiled, registry, Options{})
	_, err := r.Manager().StartEntry()
	must(t, err)
	if got != 3 || calls != 1 {
		t.Fatalf("initial snapshot delivered an intermediate value: got=%d calls=%d", got, calls)
	}
	n = 1
	step := func() {
		n++
		if err := r.Update(0); err != nil {
			panic(err)
		}
		if got != n+2 || calls != n {
			panic("expected exactly one final snapshot")
		}
	}
	for range 4 {
		step()
	}
	if allocs := testing.AllocsPerRun(100, step); allocs != 0 {
		t.Fatalf("state propagation allocated %g times", allocs)
	}
}

// Check every directed graph on four publishers, including disconnected
// chains, diamonds and feedback groups with incoming or outgoing links.
func TestStateGraphOrdersComponents(t *testing.T) {
	const size = 4
	for mask := 0; mask < 1<<(size*(size-1)); mask++ {
		var g stateGraph
		var contexts [size]Context
		var paths [size][size]bool
		for i := range contexts {
			g.addPublisher(&contexts[i])
		}
		bits := mask
		for i := range contexts {
			for j := range contexts {
				if i == j {
					continue
				}
				if bits&1 != 0 {
					g.link(&contexts[i], &contexts[j])
					paths[i][j] = true
				}
				bits >>= 1
			}
		}
		g.order()
		// Transitive closure is an independent oracle for the small graph.
		for k := range contexts {
			for i := range contexts {
				for j := range contexts {
					paths[i][j] = paths[i][j] || paths[i][k] && paths[k][j]
				}
			}
		}
		for i := range contexts {
			for j := range contexts {
				if !paths[i][j] {
					continue
				}
				a, b := contexts[i].stateRank, contexts[j].stateRank
				if paths[j][i] && a != b || !paths[j][i] && a >= b {
					t.Fatalf("graph %012b placed %d -> %d at ranks %d and %d", mask, i, j, a, b)
				}
			}
		}
	}
}

func TestStateOrderingKeepsFirstWriteOrderWithinRank(t *testing.T) {
	r := &Runtime{}
	r.dispatchState = &r.foreground
	var calls []int
	changes := make([]stateChange, 6)
	for i, rank := range []uint32{3, 1, 2, 1, 0, 2} {
		changes[i] = stateChange{source: &Context{stateRank: rank}, queued: true, publish: func() error {
			calls = append(calls, i)
			if i == 1 {
				r.changes = append(r.changes, &changes[5])
			}
			return nil
		}}
		if i < 5 {
			r.changes = append(r.changes, &changes[i])
		}
	}
	must(t, r.publishStates())
	if !slices.Equal(calls, []int{4, 1, 3, 2, 5, 0}) || len(r.readyStates) != 0 || len(r.changes) != 0 {
		t.Fatalf("unstable state delivery: %v", calls)
	}
}
