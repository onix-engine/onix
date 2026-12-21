//go:build linux && !android && !openharmony && !onix_drm

package systray

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	watcherName   = "org.kde.StatusNotifierWatcher"
	itemInterface = "org.kde.StatusNotifierItem"
	menuInterface = "com.canonical.dbusmenu"
	itemPath      = "/StatusNotifierItem"
	menuPath      = "/Menu"
)

type backend struct {
	window interface{ Wake() }
	conn   *dbus.Conn
	events chan int32
	title  string
	menu   dbusMenu
	mu     sync.Mutex
}

// Field order in D-Bus structs is defined by the wire protocol.
type pixmap struct {
	Width, Height *int32
	Data          []byte
}

type tooltip struct {
	Icon               string
	Pixmaps            *[]pixmap
	Title, Description string
}

func iconProperties(title string, icon image.Image) prop.Map {
	name := "application-x-executable"
	var icons []pixmap
	if icon != nil {
		name = ""
		r := icon.Bounds()
		img := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(img, img.Bounds(), icon, r.Min, draw.Src)
		for i := 0; i < len(img.Pix); i += 4 {
			p := img.Pix[i : i+4]
			p[0], p[1], p[2], p[3] = p[3], p[0], p[1], p[2]
		}
		icons = []pixmap{{new(int32(r.Dx())), new(int32(r.Dy())), img.Pix}}
	}
	return prop.Map{itemInterface: {
		"Category": {Value: "ApplicationStatus"}, "Status": {Value: "Active"},
		"Id": {Value: title}, "Title": {Value: title},
		"IconName": {Value: name}, "IconPixmap": {Value: icons},
		"ToolTip":    {Value: tooltip{Title: title, Pixmaps: &icons}},
		"ItemIsMenu": {Value: true}, "Menu": {Value: dbus.ObjectPath(menuPath)},
	}}
}

type notifier struct{}

func (notifier) Activate(int32, int32) *dbus.Error          { return nil }
func (notifier) SecondaryActivate(int32, int32) *dbus.Error { return nil }
func (notifier) ContextMenu(int32, int32) *dbus.Error       { return nil }
func (notifier) Scroll(int32, string) *dbus.Error           { return nil }

func export[T notifier | *dbusMenu](conn *dbus.Conn, path dbus.ObjectPath, name string, object T, properties prop.Map) error {
	if err := conn.Export(object, path, name); err != nil {
		return err
	}
	props, err := prop.Export(conn, path, properties)
	if err != nil {
		return err
	}
	service := introspect.Interface{Name: name, Methods: introspect.Methods(object), Properties: props.Introspection(name)}
	if name == menuInterface {
		service.Signals = []introspect.Signal{{Name: "LayoutUpdated", Args: []introspect.Arg{{Type: "u"}, {Type: "i"}}}}
	} else {
		service.Signals = []introspect.Signal{{Name: "NewIcon"}, {Name: "NewToolTip"}}
	}
	node := introspect.NewIntrospectable(&introspect.Node{Name: string(path), Interfaces: []introspect.Interface{service, prop.IntrospectData}})
	return conn.Export(node, path, "org.freedesktop.DBus.Introspectable")
}

func (b *backend) open(title string, icon image.Image, _ bool) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	b.conn, b.events, b.title = conn, make(chan int32, 16), title
	b.menu.owner = b
	if err := export(conn, itemPath, itemInterface, notifier{}, iconProperties(title, icon)); err != nil {
		conn.Close()
		return err
	}
	if err := export(conn, menuPath, menuInterface, &b.menu, prop.Map{menuInterface: {
		"Version": {Value: uint32(3)}, "Status": {Value: "normal"}, "TextDirection": {Value: "ltr"}, "IconThemePath": {Value: []string{}},
	}}); err != nil {
		conn.Close()
		return err
	}
	return nil
}

func (b *backend) setIcon(icon image.Image, _ bool) error {
	// Publish the name, pixels and tooltip together. The previous pixels may
	// still be in use by a concurrent GetAll response.
	if _, err := prop.Export(b.conn, itemPath, iconProperties(b.title, icon)); err != nil {
		return err
	}
	if err := b.conn.Emit(itemPath, itemInterface+".NewIcon"); err != nil {
		return err
	}
	return b.conn.Emit(itemPath, itemInterface+".NewToolTip")
}

func (b *backend) register() error {
	ctx, cancel := context.WithTimeout(b.conn.Context(), 5*time.Second)
	defer cancel()
	watcher := b.conn.Object(watcherName, "/StatusNotifierWatcher")
	return watcher.CallWithContext(ctx, watcherName+".RegisterStatusNotifierItem", 0, itemPath).Err
}

func (b *backend) watch() error {
	signals := make(chan *dbus.Signal, 4)
	b.conn.Signal(signals)
	if err := b.conn.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, watcherName)); err != nil {
		return err
	}
	if err := b.register(); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	go func() {
		for signal := range signals {
			if signal != nil && len(signal.Body) == 3 && signal.Body[0] == watcherName && signal.Body[2] != "" {
				_ = b.register()
			}
		}
		b.wake()
	}()
	return nil
}

func (b *backend) close() { b.conn.Close() }

func (b *backend) wake() {
	select {
	case b.events <- -1:
	default:
	}
	b.wakeWindow()
}

func (b *backend) wakeWindow() {
	b.mu.Lock()
	if b.window != nil {
		b.window.Wake()
	}
	b.mu.Unlock()
}

func (b *backend) setWindow(window interface{ Wake() }) {
	b.mu.Lock()
	b.window = window
	b.mu.Unlock()
}

func (b *backend) next(wait bool) int32 {
	if !b.conn.Connected() {
		return -1
	}
	if wait {
		return <-b.events
	}
	select {
	case id := <-b.events:
		return id
	default:
		return 0
	}
}

type dbusMenu struct {
	owner    *backend
	nodes    map[int32]menuNode
	mu       sync.RWMutex
	revision uint32
}

type menuNode struct {
	id       *int32
	props    map[string]dbus.Variant
	children []int32
}

func (b *backend) setMenu(m *menu, items []Item) error {
	nodes := make(map[int32]menuNode)
	root := menuNode{id: new(int32), props: map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")}}
	root.children = buildMenu(nodes, m, items, false)
	nodes[0] = root
	d := &b.menu
	d.mu.Lock()
	d.nodes = nodes
	d.revision++
	revision := d.revision
	d.mu.Unlock()
	if revision == 1 {
		return b.watch()
	}
	return b.conn.Emit(menuPath, menuInterface+".LayoutUpdated", revision, int32(0))
}

func buildMenu(nodes map[int32]menuNode, m *menu, items []Item, disabled bool) []int32 {
	ids := make([]int32, len(items))
	for i, item := range items {
		off := disabled || item.Disabled
		ids[i] = m.add(item, off)
		p := make(map[string]dbus.Variant)
		node := menuNode{id: &ids[i], props: p}
		if item.Separator {
			p["type"] = dbus.MakeVariant("separator")
		} else {
			p["label"] = dbus.MakeVariant(strings.ReplaceAll(item.Label, "_", "__"))
			p["enabled"] = dbus.MakeVariant(!off)
			p["visible"] = dbus.MakeVariant(true)
			if item.Checked {
				p["toggle-type"] = dbus.MakeVariant("checkmark")
				p["toggle-state"] = dbus.MakeVariant(int32(1))
			}
			if len(item.Submenu) > 0 {
				p["children-display"] = dbus.MakeVariant("submenu")
				node.children = buildMenu(nodes, m, item.Submenu, off)
			}
		}
		nodes[ids[i]] = node
	}
	return ids
}

type layout struct {
	ID         *int32
	Properties map[string]dbus.Variant
	Children   []dbus.Variant
}

func (n menuNode) properties(names []string) map[string]dbus.Variant {
	if len(names) == 0 {
		return n.props
	}
	p := make(map[string]dbus.Variant, len(names))
	for _, name := range names {
		if v, ok := n.props[name]; ok {
			p[name] = v
		}
	}
	return p
}

func (d *dbusMenu) layout(id, depth int32, names []string) layout {
	node := d.nodes[id]
	l := layout{ID: node.id, Properties: node.properties(names)}
	if depth != 0 && len(node.children) > 0 {
		l.Children = make([]dbus.Variant, len(node.children))
		for i, child := range node.children {
			l.Children[i] = dbus.MakeVariant(d.layout(child, depth-1, names))
		}
	}
	return l
}

func (d *dbusMenu) GetLayout(id, depth int32, names []string) (uint32, layout, *dbus.Error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if _, ok := d.nodes[id]; !ok {
		return 0, layout{}, dbus.NewError(menuInterface+".Error.UnknownId", nil)
	}
	return d.revision, d.layout(id, depth, names), nil
}

type itemProps struct {
	ID         *int32
	Properties map[string]dbus.Variant
}

func (d *dbusMenu) GetGroupProperties(ids []int32, names []string) ([]itemProps, *dbus.Error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var result []itemProps
	if len(ids) == 0 {
		for _, node := range d.nodes {
			result = append(result, itemProps{node.id, node.properties(names)})
		}
	} else {
		for _, id := range ids {
			if node, ok := d.nodes[id]; ok {
				result = append(result, itemProps{node.id, node.properties(names)})
			}
		}
	}
	return result, nil
}

func (d *dbusMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if value, ok := d.nodes[id].props[name]; ok {
		return value, nil
	}
	return dbus.Variant{}, prop.ErrPropNotFound
}

func (d *dbusMenu) Event(id int32, event string, _ dbus.Variant, _ uint32) *dbus.Error {
	if event == "clicked" && id > 0 {
		b := d.owner
		select {
		case b.events <- id:
			b.wakeWindow()
		case <-b.conn.Context().Done():
		}
	}
	return nil
}

type menuEvent struct {
	ID        *int32
	Event     *string
	Data      dbus.Variant
	Timestamp uint32
}

func (d *dbusMenu) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		d.Event(*e.ID, *e.Event, e.Data, e.Timestamp)
	}
	return nil, nil
}

func (*dbusMenu) AboutToShow(int32) (bool, *dbus.Error)                    { return false, nil }
func (*dbusMenu) AboutToShowGroup([]int32) ([]int32, []int32, *dbus.Error) { return nil, nil, nil }
