package node

import (
	"strconv"
	"testing"
	"unsafe"
)

func TestArenaCloneSubtree(t *testing.T) {
	for _, compact := range []bool{false, true} {
		name := "shared"
		if compact {
			name = "compact"
		}
		t.Run(name, func(t *testing.T) {
			var arena Arena
			clone := arena.Clone
			if compact {
				clone = arena.CloneCompact
			}
			if clone(nil) != nil {
				t.Fatal("nil source produced a node")
			}
			root := NewElement("svg", Attribute{"id", "icon"}, Attribute{"hidden", ""})
			root.Namespace, root.Order = SVG, 21
			root.States.Set(1, true)
			root.States.Set(2, false)
			NewDocument().AppendChild(root)
			child := NewElement("title")
			for i := range smallAttributeLimit + 1 {
				child.SetAttr("key"+strconv.Itoa(i), "icon")
			}
			child.AppendChild(NewText("icon"))
			root.Children = append(root.Children, nil)
			root.AppendChild(child)
			root.AppendChild(NewText("end"))

			copyRoot := clone(root)
			if copyRoot == root || copyRoot.Parent != nil || copyRoot.Type != root.Type || copyRoot.Data != root.Data ||
				copyRoot.Namespace != root.Namespace || copyRoot.Order != root.Order || copyRoot.States != root.States {
				t.Fatal("root metadata or parent was not preserved")
			}
			index := 1
			if compact {
				index = 0
			}
			if len(copyRoot.Children) != index+2 || !compact && copyRoot.Children[0] != nil {
				t.Fatalf("unexpected children for %s clone", name)
			}
			copyChild := copyRoot.Children[index]
			if copyChild == child || copyChild.Parent != copyRoot || len(copyChild.Children) != 1 ||
				copyChild.Children[0].Parent != copyChild || copyRoot.TextContent() != "iconend" {
				t.Fatal("cloned tree lost parent links or child order")
			}
			if !root.EqualAttributes(copyRoot) || !child.EqualAttributes(copyChild) ||
				(root.data == copyRoot.data) == compact || (child.data == copyChild.data) == compact {
				t.Fatal("incorrect attribute copy or sharing")
			}
			if compact {
				data := unsafe.StringData(copyChild.Children[0].Data)
				if data == unsafe.StringData(child.Children[0].Data) || data != unsafe.StringData(copyRoot.AttrValue("id")) ||
					data != unsafe.StringData(copyChild.AttrValue("key0")) {
					t.Fatal("compact clone did not own and deduplicate its strings")
				}
			}
			root.SetAttr("id", "changed")
			copyChild.SetAttr("key0", "changed")
			if copyRoot.AttrValue("id") != "icon" || child.AttrValue("key0") != "icon" {
				t.Fatal("attribute mutation leaked across clones")
			}

			arena.Reset()
			reused := clone(NewText("new"))
			if reused != copyRoot || reused.AttrCount() != 0 || len(reused.Children) != 0 || reused.Order != 0 || reused.Namespace != HTML || reused.States != (StateSet[uint16]{}) {
				t.Fatal("reset did not clear the reused node")
			}
		})
	}
}

func TestArenaCloneReusesStorage(t *testing.T) {
	var arena Arena
	root := NewElement("p", Attribute{"id", "item"})
	for range 10 {
		root.AppendChild(NewText("text"))
	}
	if allocs := testing.AllocsPerRun(50, func() {
		arena.Reset()
		arena.Clone(root)
	}); allocs != 0 {
		t.Fatalf("warm clone allocations = %v", allocs)
	}
}

func TestArenaCloneIndependentChildLists(t *testing.T) {
	root := NewDocument()
	for _, name := range []string{"left", "right"} {
		child := NewElement("div")
		child.AppendChild(NewText(name))
		root.AppendChild(child)
	}
	var arena Arena
	for range 2 {
		clone := arena.Clone(root)
		clone.Children[0].AppendChild(NewText("!"))
		if clone.TextContent() != "left!right" || root.TextContent() != "leftright" {
			t.Fatal("appending to a cloned node overwrote a sibling or the original")
		}
		arena.Reset()
	}
}
