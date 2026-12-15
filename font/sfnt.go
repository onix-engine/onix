package font

import (
	"encoding/binary"
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"strconv"
)

type tableRecord struct {
	Tag      string
	Checksum uint32
	Offset   uint32
	Length   uint32
}

type sfnt struct {
	Tables     map[string]tableRecord
	Data       []byte
	ScalerType uint32
}

func parseSFNT(data []byte, index int) (*sfnt, error) {
	if len(data) < 12 {
		return nil, errors.New("sfnt header too short")
	}
	directoryOffset := 0
	if string(data[:4]) == "ttcf" {
		fontCount := int(binary.BigEndian.Uint32(data[8:12]))
		if index < 0 || index >= fontCount {
			return nil, errors.New("font collection index " + strconv.Itoa(index) + " out of range [0, " + strconv.Itoa(fontCount) + ")")
		}
		offsetTableEnd := 12 + fontCount*4
		if fontCount < 1 || offsetTableEnd > len(data) {
			return nil, errors.New("font collection offset table truncated")
		}
		directoryOffset = int(binary.BigEndian.Uint32(data[12+index*4 : 16+index*4]))
		if directoryOffset < 0 || directoryOffset+12 > len(data) {
			return nil, errors.New("font collection directory " + strconv.Itoa(index) + " out of bounds")
		}
	} else if index != 0 {
		return nil, errors.New("font index must be zero for a single font")
	}

	numTables := int(binary.BigEndian.Uint16(data[directoryOffset+4 : directoryOffset+6]))
	if len(data) < directoryOffset+12+numTables*16 {
		return nil, errors.New("sfnt table directory truncated")
	}

	font := &sfnt{
		ScalerType: binary.BigEndian.Uint32(data[directoryOffset : directoryOffset+4]),
		Tables:     make(map[string]tableRecord, numTables),
		Data:       data,
	}

	for i := 0; i < numTables; i++ {
		offset := directoryOffset + 12 + i*16
		record := tableRecord{
			Tag:      string(data[offset : offset+4]),
			Checksum: binary.BigEndian.Uint32(data[offset+4 : offset+8]),
			Offset:   binary.BigEndian.Uint32(data[offset+8 : offset+12]),
			Length:   binary.BigEndian.Uint32(data[offset+12 : offset+16]),
		}
		end := int(record.Offset + record.Length)
		if int(record.Offset) > len(data) || end > len(data) || end < int(record.Offset) {
			return nil, errors.New("table " + strconv.Quote(record.Tag) + " out of bounds")
		}
		font.Tables[record.Tag] = record
	}

	return font, nil
}

func (s *sfnt) table(tag string) ([]byte, error) {
	if data, ok := s.lookup(tag); ok {
		return data, nil
	}
	return nil, errutil.Quoted("missing table ", tag)
}

func (s *sfnt) lookup(tag string) ([]byte, bool) {
	record, ok := s.Tables[tag]
	if !ok {
		return nil, false
	}
	return s.Data[record.Offset : record.Offset+record.Length], true
}
