package style

// BackgroundLayerCount includes the primary layer, whose image may be none.
func (computed *ComputedStyle) BackgroundLayerCount() int {
	return 1 + len(computed.ExtraBackgroundLayers)
}

// BackgroundLayer returns a borrowed layer. Interned styles must not be mutated.
func (computed *ComputedStyle) BackgroundLayer(index int) *BackgroundLayer {
	if index == 0 {
		return &computed.Background
	}
	return &computed.ExtraBackgroundLayers[index-1]
}

func ensureBackgroundLayerCount(computed *ComputedStyle, count int) {
	for computed.BackgroundLayerCount() < count {
		computed.ExtraBackgroundLayers = append(computed.ExtraBackgroundLayers, initialStyle.Background)
	}
}
