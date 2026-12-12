// Package ontex reads and writes the ONIXTEX1 container: a block-compressed
// texture together with the mip chain the build already generated.
//
// The container exists because compressed textures cannot be uploaded the way
// RGBA8 images are. A sampler cannot generate mips for block data, and a 4x4
// block has no meaningful partial update, so the build has to ship the whole
// chain and the runtime has to hand it to the device untouched.
package ontex

import (
	"encoding/binary"
	"errors"
	"strconv"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/texcontainer"
	"github.com/onix-engine/onix/render"
)

const (
	// Extension is the suffix the build pipeline writes.
	Extension = ".ontex"

	magicSize  = texcontainer.MagicSize
	headerSize = texcontainer.HeaderSize
)

// Flags recorded alongside the compressed payload.
const (
	// FlagPremultipliedAlpha marks colour channels already scaled by alpha.
	// Compressed payloads bake this in, so the runtime cannot infer it.
	FlagPremultipliedAlpha = 1 << 0
	// FlagASTCVariant appends a matching ASTC 4x4 mip chain after the BC chain.
	FlagASTCVariant = 1 << 1
)

var magic = texcontainer.Magic

// Image is a container payload. Data holds every mip level concatenated from the
// largest down to 1x1, which is the order the device uploads them in.
type Image struct {
	Data           []byte
	Width, Height  int
	Levels         int
	Format         render.TextureFormat
	Premultiplied  bool
	HasASTCVariant bool
}

// Marshal encodes a container. It rejects payloads whose length does not match
// the mip chain the header describes, so a corrupt build fails loudly instead of
// uploading garbage.
func Marshal(image Image) ([]byte, error) {
	if err := image.validate(); err != nil {
		return nil, err
	}
	if err := image.validatePayload(); err != nil {
		return nil, err
	}
	data := make([]byte, headerSize+len(image.Data))
	copy(data, magic[:])
	data[8] = byte(image.Format)
	if image.Premultiplied {
		data[9] = FlagPremultipliedAlpha
	}
	if image.HasASTCVariant {
		data[9] |= FlagASTCVariant
	}
	data[10] = byte(image.Levels)
	binary.LittleEndian.PutUint32(data[12:], uint32(image.Width))
	binary.LittleEndian.PutUint32(data[16:], uint32(image.Height))
	copy(data[headerSize:], image.Data)
	return data, nil
}

// Unmarshal reads a container header and borrows the payload from data. Decode
// takes its own copy so the source can be released before GPU upload.
func Unmarshal(data []byte) (Image, error) {
	if len(data) < headerSize {
		return Image{}, errors.New("ontex: truncated header")
	}
	if [magicSize]byte(data[:magicSize]) != magic {
		return Image{}, errors.New("ontex: not an ONIXTEX1 container")
	}
	image := Image{
		Format:         render.TextureFormat(data[8]),
		Premultiplied:  data[9]&FlagPremultipliedAlpha != 0,
		HasASTCVariant: data[9]&FlagASTCVariant != 0,
		Levels:         int(data[10]),
		Width:          int(binary.LittleEndian.Uint32(data[12:])),
		Height:         int(binary.LittleEndian.Uint32(data[16:])),
	}
	if data[11] != 0 {
		return Image{}, errors.New("ontex: unsupported header flags 0x" + errutil.Hex(uint64(data[11]), 2))
	}
	// Validate the header before sizing the payload, so a corrupt depth cannot
	// be silently clamped into a valid-looking chain.
	if err := image.validate(); err != nil {
		return Image{}, err
	}
	image.Data = data[headerSize:]
	if err := image.validatePayload(); err != nil {
		return Image{}, err
	}
	return image, nil
}

func (image Image) validate() error {
	if !image.Format.Valid() || !image.Format.Compressed() {
		return errors.New("ontex: " + image.Format.Name() + " is not a block-compressed format")
	}
	if image.Width <= 0 || image.Height <= 0 {
		return errors.New("ontex: invalid dimensions " + strconv.Itoa(image.Width) + "x" + strconv.Itoa(image.Height))
	}
	if depth := render.MipLevels(image.Width, image.Height); image.Levels <= 0 || image.Levels > depth {
		return errors.New("ontex: " + strconv.Itoa(image.Width) + "x" + strconv.Itoa(image.Height) + " has " + strconv.Itoa(depth) + " mip levels, got " + strconv.Itoa(image.Levels))
	}
	return nil
}

func (image Image) validatePayload() error {
	expected := image.Format.ChainSize(image.Width, image.Height, image.Levels)
	if image.HasASTCVariant {
		if !image.Format.WebVariantBase() {
			return errutil.String("ontex: invalid Web texture variant ", image.Format.Name())
		}
		expected += render.TextureFormatASTC4x4.ChainSize(image.Width, image.Height, image.Levels)
	}
	if len(image.Data) != expected {
		return errors.New("ontex: " + image.Format.Name() + " " + strconv.Itoa(image.Width) + "x" + strconv.Itoa(image.Height) + " with " + strconv.Itoa(image.Levels) + " levels needs " + strconv.Itoa(expected) + " bytes, got " + strconv.Itoa(len(image.Data)))
	}
	return nil
}
