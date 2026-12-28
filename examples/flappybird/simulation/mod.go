package simulation

import (
	"github.com/onix-engine/onix/examples/flappybird/contracts"
	"github.com/onix-engine/onix/module"
)

type Mod struct {
	Frame    module.State[contracts.FlappyFrame]
	GameOver module.Out[module.Signal]
	state    *flappyState
	start    module.Slot
}

func (m *Mod) Install(c *module.Context) error {
	var err error
	if m.start, err = c.Slot("birdStart"); err != nil {
		return err
	}
	if err := module.OnSlotsChange(c, []string{"birdStart"}, m.reset); err != nil {
		return err
	}
	return m.reset(c)
}

func (m *Mod) reset(_ *module.Context) error {
	start, err := m.start.Read[[2]float32]()
	if err != nil {
		return err
	}
	position := flappyWorldPosition(start[0], start[1])
	if m.state == nil {
		m.state = newFlappyState(position)
	} else {
		m.state.birdStart = position
		m.state.reset()
	}
	return m.publish(m.state.snapshot())
}

func (m *Mod) OnAction(_ *module.Context, _ module.Signal) error {
	m.state.action()
	return m.publish(m.state.snapshot())
}

func (m *Mod) Update(_ *module.Context, tick module.Tick) error {
	previous := m.state.phase
	state := m.state.update(float64(tick.Delta))
	if err := m.publish(state); err != nil {
		return err
	}
	if state.phase == flappyGameOver && previous != flappyGameOver {
		return m.GameOver.Emit(module.Signal{})
	}
	return nil
}

func (m *Mod) publish(state flappySnapshot) error {
	return m.Frame.Set(contracts.FlappyFrame{
		Bird:   [2]float32{state.birdX, state.birdY},
		Pipes:  [2]float32{state.pipeX, state.gapCenter},
		Ground: float64(state.groundX), Score: int64(state.score), Phase: int64(state.phase),
	})
}
