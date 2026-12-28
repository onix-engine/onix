package project

import "fmt"

func (p SceneExitPolicy) MarshalText() ([]byte, error) {
	if name := p.String(); name != "" {
		return []byte(name), nil
	}
	return nil, fmt.Errorf("invalid exitPolicy %d", p)
}

func (p *SceneExitPolicy) UnmarshalText(text []byte) error {
	switch string(text) {
	case "destroy":
		*p = SceneExitDestroy
	case "retain":
		*p = SceneExitRetain
	default:
		return fmt.Errorf("exitPolicy: expected destroy or retain, got %q", text)
	}
	return nil
}
