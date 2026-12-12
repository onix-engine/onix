package font

import (
	"encoding/binary"
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"strconv"
)

const (
	cff2OpVariationStore  = 24
	cff2DictVSIndex       = 22
	cff2DictBlend         = 23
	cff2CharStringVSIndex = 15
	cff2CharStringBlend   = 16
)

func parseCFF2(data []byte, numGlyphs uint16) (*cffFont, error) {
	const headerSize = 5
	if len(data) < headerSize || data[0] != 2 || data[2] != headerSize {
		return nil, errors.New("invalid cff2 header")
	}
	topEnd := headerSize + int(binary.BigEndian.Uint16(data[3:]))
	if topEnd > len(data) {
		return nil, errors.New("cff2 top dict out of bounds")
	}
	topDict, err := parseCFFDict(data[headerSize:topEnd])
	if err != nil {
		return nil, errutil.Wrap("parse cff2 top dict: ", err)
	}
	globalSubrs, _, err := parseCFFIndexWithCountSize(data, topEnd, 4)
	if err != nil {
		return nil, errutil.Wrap("parse cff2 global subrs: ", err)
	}
	charStringsOffset, ok := dictInt(topDict, cffOpCharStrings, 0)
	if !ok || charStringsOffset < headerSize {
		return nil, errors.New("cff2 top dict missing CharStrings offset")
	}
	charStrings, _, err := parseCFFIndexWithCountSize(data, charStringsOffset, 4)
	if err != nil {
		return nil, errutil.Wrap("parse cff2 charstrings: ", err)
	}
	if charStrings.Len() == 0 || charStrings.Len() != int(numGlyphs) {
		return nil, errors.New("cff2 charstrings count " + strconv.Itoa(charStrings.Len()) + " does not match maxp glyph count " + strconv.FormatUint(uint64(numGlyphs), 10))
	}
	var variations cff2Variations
	if offset, ok := dictInt(topDict, cff2OpVariationStore, 0); ok {
		variations, err = parseCFF2Variations(data, offset)
		if err != nil {
			return nil, err
		}
	}

	fdArrayOffset, ok := dictInt(topDict, cffOpFDArray, 0)
	if !ok || fdArrayOffset < headerSize {
		return nil, errors.New("cff2 top dict missing FDArray offset")
	}
	fdArray, _, err := parseCFFIndexWithCountSize(data, fdArrayOffset, 4)
	if err != nil {
		return nil, errutil.Wrap("parse cff2 fdarray: ", err)
	}
	if fdArray.Len() == 0 || fdArray.Len() > 1<<16 {
		return nil, errutil.Int("invalid cff2 fdarray count ", fdArray.Len())
	}
	var fdSelect []uint16
	if offset, ok := dictInt(topDict, cffOpFDSelect, 0); ok {
		fdSelect, err = parseCFFFDSelect(data, offset, charStrings.Len(), fdArray.Len())
		if err != nil {
			return nil, err
		}
	} else if fdArray.Len() != 1 {
		return nil, errors.New("cff2 top dict missing FDSelect offset")
	}

	fontDicts := make([]cffFontDict, fdArray.Len())
	for i := range fontDicts {
		dict, err := parseCFFDict(fdArray.At(i))
		if err != nil {
			return nil, errutil.Wrap("parse cff2 font dict "+strconv.Itoa(i)+": ", err)
		}
		size, hasSize := dictInt(dict, cffOpPrivate, 0)
		offset, hasOffset := dictInt(dict, cffOpPrivate, 1)
		if !hasSize || !hasOffset {
			return nil, errors.New("cff2 font dict " + strconv.Itoa(i) + " missing PrivateDICT")
		}
		subrs, private, err := parseCFFPrivateLocalSubrs(data, offset, size, 4, variations)
		if err != nil {
			return nil, errutil.Wrap("parse cff2 font dict "+strconv.Itoa(i)+": ", err)
		}
		index, _ := dictInt(private, cff2DictVSIndex, 0)
		fontDicts[i] = cffFontDict{LocalSubrs: subrs, vsIndex: index}
	}

	return &cffFont{
		TopDict: topDict, CharStrings: charStrings, GlobalSubrs: globalSubrs,
		FDSelect: fdSelect, FontDicts: fontDicts, variations: variations, cff2: true,
	}, nil
}

type cff2Variations struct {
	items         [][]byte
	activeRegions []bool
}

func parseCFF2Variations(data []byte, offset int) (cff2Variations, error) {
	if offset < 0 || offset > len(data)-2 {
		return cff2Variations{}, errors.New("cff2 variation store offset out of bounds")
	}
	size := int(binary.BigEndian.Uint16(data[offset:]))
	store := data[offset+2:]
	if size < 8 || size > len(store) {
		return cff2Variations{}, errors.New("cff2 variation store length out of bounds")
	}
	store = store[:size]
	count := int(binary.BigEndian.Uint16(store[6:]))
	headerEnd := 8 + 4*count
	regionOffset := readUint(store[2:], 4)
	if binary.BigEndian.Uint16(store) != 1 || headerEnd > len(store) || regionOffset < headerEnd || regionOffset > len(store)-4 {
		return cff2Variations{}, errors.New("invalid cff2 item variation store")
	}
	regions := store[regionOffset:]
	axes := int(binary.BigEndian.Uint16(regions))
	regionCount := int(binary.BigEndian.Uint16(regions[2:]))
	regions = regions[4:]
	if axes != 0 && regionCount > len(regions)/(6*axes) {
		return cff2Variations{}, errors.New("cff2 variation region list truncated")
	}
	// At the default instance the normalized coordinates are all zero. Each
	// region either contributes its full delta or contributes nothing.
	active := make([]bool, regionCount)
	for i := range active {
		active[i] = true
		for range axes {
			start := int16(binary.BigEndian.Uint16(regions))
			peak := int16(binary.BigEndian.Uint16(regions[2:]))
			end := int16(binary.BigEndian.Uint16(regions[4:]))
			regions = regions[6:]
			// OpenType ignores an axis with a zero peak or an invalid region.
			if peak != 0 && start <= peak && peak <= end && (start >= 0 || end <= 0) {
				active[i] = false
			}
		}
	}
	items := make([][]byte, count)
	for i := range items {
		itemOffset := readUint(store[8+i*4:], 4)
		if itemOffset < headerEnd || itemOffset > len(store)-6 {
			return cff2Variations{}, errors.New("cff2 item variation data offset out of bounds")
		}
		item := store[itemOffset:]
		indices := int(binary.BigEndian.Uint16(item[4:]))
		// The word delta count is immaterial when there are no delta sets.
		if binary.BigEndian.Uint16(item) != 0 || indices > (len(item)-6)/2 {
			return cff2Variations{}, errors.New("invalid cff2 item variation data")
		}
		items[i] = item[6 : 6+indices*2]
	}
	return cff2Variations{items: items, activeRegions: active}, nil
}

func (v cff2Variations) index(stack []float64) (int, error) {
	if len(stack) != 1 || stack[0] < 0 || stack[0] >= float64(len(v.items)) || float64(int(stack[0])) != stack[0] {
		message := []byte("invalid cff2 vsindex operands [")
		for i, value := range stack {
			if i > 0 {
				message = append(message, ' ')
			}
			message = strconv.AppendFloat(message, value, 'g', -1, 64)
		}
		return 0, errors.New(string(append(message, ']')))
	}
	return int(stack[0]), nil
}

func (v cff2Variations) blend(stack []float64, index int) ([]float64, error) {
	if len(stack) == 0 || index < 0 || index >= len(v.items) {
		return nil, errors.New("invalid cff2 blend")
	}
	indices := v.items[index]
	regions := len(indices) / 2
	count := stack[len(stack)-1]
	if count < 1 || count > float64((len(stack)-1)/(1+regions)) || float64(int(count)) != count {
		return nil, errors.New("invalid cff2 blend count " + strconv.FormatFloat(count, 'g', -1, 64))
	}
	n := int(count)
	first := len(stack) - 1 - n*(1+regions)
	values := stack[first : first+n]
	deltas := stack[first+n:]
	for j := range regions {
		region := int(binary.BigEndian.Uint16(indices[j*2:]))
		if region >= len(v.activeRegions) {
			return nil, errors.New("cff2 variation region index " + strconv.Itoa(region) + " out of bounds")
		}
		if v.activeRegions[region] {
			for i := range values {
				values[i] += deltas[i*regions+j]
			}
		}
	}
	return stack[:first+n], nil
}
