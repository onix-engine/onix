package rigby2d

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/graphics"
)

// Page describes an atlas page before its texture is resolved.
type Page struct {
	Name, MinFilter, MagFilter, Repeat string
	Width, Height                      int
	PMA                                bool
}

type region struct {
	X, Y, W, H, OX, OY, OW, OH, Rotation float64
	Page                                 int
}

type atlasData struct {
	Regions map[string]region
	Pages   []Page
}

type atlas struct {
	load     func(Page) (*graphics.Texture, error)
	textures map[string]*graphics.Texture
	atlasData
}

func newAtlas(load func(Page) (*graphics.Texture, error)) atlas {
	a := atlas{load: load}
	if load != nil {
		a.textures = make(map[string]*graphics.Texture)
	}
	return a
}

func (a atlas) resolve(page *Page) error {
	if a.load == nil {
		return nil
	}
	tex := a.textures[page.Name]
	if tex == nil {
		var err error
		tex, err = a.load(*page)
		if err != nil {
			return fmt.Errorf("rigby2d: loading %q: %w", page.Name, err)
		}
		if tex == nil {
			return fmt.Errorf("rigby2d: missing page texture %q", page.Name)
		}
		a.textures[page.Name] = tex
	}
	if page.Width == 0 {
		page.Width = tex.Width
	}
	if page.Height == 0 {
		page.Height = tex.Height
	}
	return nil
}

func parseAtlas(data []byte, load func(Page) (*graphics.Texture, error)) (atlas, error) {
	a := newAtlas(load)
	if len(data) == 0 {
		return a, nil
	}
	a.Regions = make(map[string]region)
	var page *Page
	var name string
	var r region
	var index int
	finish := func() error {
		if name == "" {
			return nil
		}
		if r.W <= 0 || r.H <= 0 || page.Width <= 0 || page.Height <= 0 {
			return fmt.Errorf("rigby2d: missing or invalid dimensions for %q on %q", name, page.Name)
		}
		if r.OW <= 0 {
			r.OW = r.W
		}
		if r.OH <= 0 {
			r.OH = r.H
		}
		if index >= 0 {
			name += strconv.Itoa(index)
		}
		if _, ok := a.Regions[name]; ok {
			return fmt.Errorf("rigby2d: duplicate atlas region %q", name)
		}
		a.Regions[name] = r
		name = ""
		return nil
	}
	scan := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		key, value, field := strings.Cut(line, ":")
		if !field {
			if err := finish(); err != nil {
				return atlas{}, err
			}
			switch {
			case line == "":
				page = nil
			case page == nil:
				a.Pages = append(a.Pages, Page{Name: line, MinFilter: "Nearest", MagFilter: "Nearest", Repeat: "none"})
				page = &a.Pages[len(a.Pages)-1]
			default:
				if a.textures[page.Name] == nil {
					if err := a.resolve(page); err != nil {
						return atlas{}, err
					}
				}
				name = line
				r = region{Page: len(a.Pages) - 1}
				index = -1
			}
			continue
		}
		if page == nil {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if name == "" {
			switch key {
			case "filter":
				a, b, _ := strings.Cut(value, ",")
				page.MinFilter, page.MagFilter = strings.TrimSpace(a), strings.TrimSpace(b)
			case "repeat":
				page.Repeat = value
			case "pma":
				page.PMA = value == "true"
			case "size":
				v, err := numbers(value, 2)
				if err != nil {
					return atlas{}, err
				}
				page.Width, page.Height = int(v[0]), int(v[1])
			}
			continue
		}
		n := 0
		switch key {
		case "bounds", "offsets":
			n = 4
		case "size", "xy", "orig", "offset":
			n = 2
		case "rotate":
			if value == "true" {
				r.Rotation = 90
				continue
			}
			if value == "false" {
				continue
			}
			n = 1
		case "index":
			n = 1
		default:
			continue
		}
		v, err := numbers(value, n)
		if err != nil {
			return atlas{}, err
		}
		switch key {
		case "bounds":
			r.X, r.Y, r.W, r.H = v[0], v[1], v[2], v[3]
		case "offsets":
			r.OX, r.OY, r.OW, r.OH = v[0], v[1], v[2], v[3]
		case "size":
			r.W, r.H = v[0], v[1]
		case "xy":
			r.X, r.Y = v[0], v[1]
		case "orig":
			r.OW, r.OH = v[0], v[1]
		case "offset":
			r.OX, r.OY = v[0], v[1]
		case "rotate":
			r.Rotation = v[0]
		case "index":
			index = int(v[0])
		}
	}
	if err := scan.Err(); err != nil {
		return atlas{}, err
	}
	if err := finish(); err != nil {
		return atlas{}, err
	}
	if len(a.Regions) == 0 {
		return atlas{}, fmt.Errorf("rigby2d: atlas has no regions")
	}
	return a, nil
}

func numbers(value string, n int) ([4]float64, error) {
	var v [4]float64
	for i := range n {
		a, rest, more := strings.Cut(value, ",")
		x, err := strconv.Atoi(strings.TrimSpace(a))
		if err != nil || more != (i < n-1) {
			return v, fmt.Errorf("rigby2d: invalid atlas field %q", value)
		}
		v[i] = float64(x)
		value = rest
	}
	return v, nil
}

type imageFrame struct {
	texture *graphics.Texture
	page    *Page
	name    string
	uv      []point
	quad    [4]point
}

func (a atlas) frame(name string, att *attachment, src *attachmentFile) (imageFrame, error) {
	var page *Page
	r, ok := a.Regions[name]
	if ok {
		if uint(r.Page) >= uint(len(a.Pages)) {
			return imageFrame{}, fmt.Errorf("rigby2d: invalid atlas page for %q", name)
		}
		page = &a.Pages[r.Page]
	} else {
		if a.Regions != nil {
			return imageFrame{}, fmt.Errorf("rigby2d: missing image %q", name)
		}
		page = &Page{Name: name}
		if err := a.resolve(page); err != nil {
			return imageFrame{}, err
		}
		page.Width, page.Height = max(1, page.Width), max(1, page.Height)
		w, h := float64(page.Width), float64(page.Height)
		r = region{W: w, H: h, OW: w, OH: h}
	}
	frame := imageFrame{name: name, page: page, texture: a.textures[page.Name]}
	dx, dy := r.OX, r.OH-r.H-r.OY
	w, h := r.W, r.H
	if math.Abs(math.Mod(r.Rotation, 180)) == 90 {
		w, h = h, w
	}
	sn, cs := math.Sincos(-r.Rotation * deg)
	cx, cy := r.X+w/2, r.Y+h/2
	uv := func(x, y float64) point {
		x = min(max(x, 0), r.W) - r.W/2
		y = min(max(y, 0), r.H) - r.H/2
		return point{(cx + x*cs - y*sn) / float64(page.Width), (cy + x*sn + y*cs) / float64(page.Height)}
	}
	if att.kind == "region" {
		m := makeTransform(src.X, src.Y, src.Rotation, fallback(src.ScaleX, 1), fallback(src.ScaleY, 1), 0, 0).matrix()
		frame.uv = make([]point, 4)
		for i, p := range [4]point{{0, 0}, {r.W, 0}, {r.W, r.H}, {0, r.H}} {
			frame.quad[i] = m.apply(point{((dx+p.x)/r.OW - .5) * src.Width, (.5 - (dy+p.y)/r.OH) * src.Height})
			frame.uv[i] = uv(p.x, p.y)
		}
	} else {
		frame.uv = make([]point, len(att.mesh.uv)/2)
		for i := range frame.uv {
			frame.uv[i] = uv(att.mesh.uv[2*i]*r.OW-dx, att.mesh.uv[2*i+1]*r.OH-dy)
		}
	}
	return frame, nil
}
