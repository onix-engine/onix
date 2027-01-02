package resources

import (
	_ "embed"
	"encoding/json"
	"path"
	"strings"
	"sync"
	"unicode"

	"github.com/onix-engine/onix/graphics"
	graphicswebp "github.com/onix-engine/onix/graphics/codec/webp"
)

//go:embed images/file-icons.webp
var fileIconsWebP []byte

//go:embed images/file-icons.atlas.json
var fileIconsMetadata []byte

var fileIcons struct {
	atlas *graphics.Atlas
	sync.Mutex
}

// FileIconTexture reuses regions of one shared texture; warmed lookups allocate
// nothing. The retained WebP can recreate the atlas after a device is disposed.
func FileIconTexture(name string) *graphics.Texture {
	fileIcons.Lock()
	defer fileIcons.Unlock()
	if fileIcons.atlas == nil || !fileIcons.atlas.Valid() {
		var metadata graphics.AtlasMetadata
		if err := json.Unmarshal(fileIconsMetadata, &metadata); err != nil {
			panic(err)
		}
		texture, err := graphicswebp.Decode(fileIconsWebP, graphics.TextureOptions{Mipmap: true, Usage: graphics.ResourceUsageDefault})
		if err != nil {
			panic(err)
		}
		fileIcons.atlas, err = graphics.NewAtlas(texture, &metadata)
		if err != nil {
			panic(err)
		}
	}
	return fileIcons.atlas.SubTexture(name)
}

const FileIconPrefix = "onix-file-icons/"

// FileIconName returns the atlas region for the file.
func FileIconName(filename string, directory bool) string {
	return FileIconSource(filename, directory)[len(FileIconPrefix):]
}

func iconExtension(name string, lower []byte) []byte {
	lower = lower[:0]
	for _, r := range path.Ext(name) {
		r = unicode.ToLower(r)
		if r > unicode.MaxASCII || len(lower) == cap(lower) {
			return nil
		}
		lower = append(lower, byte(r))
	}
	return lower
}

// FileIconSource identifies formats without opening files. Structured resource
// suffixes take precedence over the generic JSON icon.
func FileIconSource(filename string, directory bool) string {
	if directory {
		return FileIconPrefix + "folder"
	}
	name := path.Base(filename)
	var buf [16]byte
	extension := string(iconExtension(name, buf[:]))
	if extension == ".json" {
		if strings.EqualFold(name, "mod.json") {
			return FileIconPrefix + "module"
		}
		extension = string(iconExtension(name[:len(name)-len(extension)], buf[:]))
		if strings.HasPrefix(filename, "resources/scenes/") {
			return FileIconPrefix + "scene"
		}
		switch extension {
		case ".mat", ".material":
			return FileIconPrefix + "material"
		case ".anim", ".animation":
			return FileIconPrefix + "animation"
		case ".tile", ".tilemap", ".tileset":
			return FileIconPrefix + "tile"
		case ".atlas":
			return FileIconPrefix + "image"
		default:
			return FileIconPrefix + "json"
		}
	}
	switch extension {
	case ".ttf", ".otf", ".woff", ".woff2":
		return FileIconPrefix + "font"
	case ".gltf", ".glb", ".obj", ".fbx", ".mqo", ".stl", ".blend":
		return FileIconPrefix + "model"
	case ".wav", ".mp3", ".ogg", ".flac", ".aac", ".m4a":
		return FileIconPrefix + "audio"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".avif", ".ktx", ".ktx2", ".dds", ".ontex", ".atlas", ".hdr", ".exr":
		return FileIconPrefix + "image"
	case ".mat", ".material":
		return FileIconPrefix + "material"
	case ".wgsl", ".glsl", ".vert", ".frag", ".geom", ".comp", ".hlsl", ".metal", ".spv", ".shader":
		return FileIconPrefix + "shader"
	case ".scene":
		return FileIconPrefix + "scene"
	case ".go", ".js", ".ts", ".jsx", ".tsx", ".lua", ".py", ".cs", ".rs", ".c", ".h", ".cpp", ".sh":
		return FileIconPrefix + "script"
	case ".mp4", ".webm", ".mov", ".avi", ".mkv":
		return FileIconPrefix + "video"
	case ".anim", ".animation", ".skel":
		return FileIconPrefix + "animation"
	case ".txt", ".md", ".html", ".css", ".xml", ".yaml", ".yml", ".toml", ".csv", ".mod", ".sum":
		return FileIconPrefix + "text"
	case ".tile", ".tilemap", ".tileset", ".tmx", ".tmj", ".tsj":
		return FileIconPrefix + "tile"
	default:
		return FileIconPrefix + "binary"
	}
}
