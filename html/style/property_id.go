package style

//go:generate go run gen_properties.go

// Property IDs are resolved once when stylesheet or inline declarations compile.
// The cascade keeps only populated slots and reuses their value storage.
type propertyID uint8

func (id propertyID) isTransition() bool {
	return id >= propertyTransition && id <= propertyTransitionDelay
}

func (id propertyID) isAnimation() bool {
	return id >= propertyAnimation && id <= propertyAnimationPlayState
}

func (id propertyID) name() string {
	return propertyNames[propertyNameOffsets[id]:propertyNameOffsets[id+1]]
}

func (id propertyID) keywords() []string {
	span := propertyKeywords[id]
	return keywordValues[span.start:span.end]
}

// IDs follow declaration order within their group.
type cascadePropertyOrder struct {
	id    propertyID
	group uint8
}

func lookupCascadeProperty(name string) cascadePropertyOrder {
	if len(name) == 0 || len(name) > maxPropertyNameLen {
		return cascadePropertyOrder{}
	}
	var bucket uint8
	for i := range len(name) {
		bucket = (bucket ^ name[i]) * 147
	}
	for {
		order := cascadePropertyBuckets[bucket]
		if order.id == propertyInvalid || order.id.name() == name {
			return order
		}
		bucket++
	}
}

type cascadedValues struct {
	entries []cascadedValue
	indices [propertyCount]uint8
}

func (v *cascadedValues) reset() {
	for i := range v.entries {
		entry := &v.entries[i]
		v.indices[entry.order.id] = 0
		entry.preparedDeclaration = nil
	}
	v.entries = v.entries[:0]
}

func (v *cascadedValues) get(id propertyID) *cascadedValue {
	if position := v.indices[id]; position != 0 {
		return &v.entries[position-1]
	}
	return nil
}
