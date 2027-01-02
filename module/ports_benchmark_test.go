package module

import (
	"reflect"
	"testing"

	"github.com/onix-engine/onix/project"
)

type bindingProbe struct {
	frame  State[[128]uint64]
	action Out[int]
}

func (*bindingProbe) receive(*Context, [128]uint64) error { return nil }
func (*bindingProbe) handle(*Context, int) error          { return nil }

// Many instances and fields can share the same snapshot declaration.
func BenchmarkStateStructBinding(b *testing.B) {
	type point struct{ X, Y int }
	type rectangle struct{ Min, Max point }
	type snapshot struct{ Current, Previous, Target rectangle }
	owners := make([]Context, 512)
	b.ReportAllocs()
	for b.Loop() {
		var p Ports
		for i := range owners {
			p.owner = &owners[i]
			var state State[snapshot]
			p.State("Bounds", &state)
		}
		if p.err != nil {
			b.Fatal(p.err)
		}
	}
}

// Measure binding separately from resource loading and entity construction.
// All instances use the same behavior, only the connection density changes.
func BenchmarkPortBinding(b *testing.B) {
	const instances = 512
	hooks := Lifecycle[bindingProbe]{Ports: func(p *Ports, m *bindingProbe) {
		p.State("Frame", &m.frame)
		p.Out("Action", &m.action)
		if p.HasInput("Receive") {
			p.In("Receive", m.receive)
		}
		if p.HasInput("Handle") {
			p.In("Handle", m.handle)
		}
	}}
	install := hooks.installer(func() bindingProbe { return bindingProbe{} })
	for _, test := range []struct {
		name  string
		count int
	}{{"idle", 0}, {"sparse", 4}, {"dense", instances}} {
		b.Run(test.name, func(b *testing.B) {
			var compiled project.CompiledScene
			for i := range int32(test.count) {
				to := (i + 1) % instances
				compiled.Connections = append(compiled.Connections,
					project.CompiledConnection{Source: i, Output: "Frame", Target: to, Input: "Receive"},
					project.CompiledConnection{Source: i, Output: "Action", Target: to, Input: "Handle"})
			}
			r := &Runtime{options: Options{EventCapacity: 256, PayloadCapacity: 8}, typedStores: make(map[reflect.Type]valueStore)}
			s := &Scene{runtime: r, compiled: &compiled, modules: make([]Context, instances)}
			b.ReportAllocs()
			for b.Loop() {
				for i := range s.modules {
					c := &s.modules[i]
					r.initContext(c, s, i, nil, true)
					if err := install(c); err != nil {
						b.Fatal(err)
					}
				}
				if err := s.connectPorts(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
