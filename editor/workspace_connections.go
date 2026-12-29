package editor

import (
	"fmt"
	"go/ast"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
)

// Go declarations change on file refresh. Instance names and the applicable
// subset of declarations change on scene edits, including undo and redo.
type workspacePorts struct {
	packages  map[string]*moduleGoPackage
	known     map[string]bool
	outputs   map[string]moduleOutput
	inputs    map[string]string
	receivers map[string][]string
	err       error
	scene     project.SceneID
	sources   []string
	revision  uint64
}

func (w *WorkspaceDocument) scenePorts() *workspacePorts {
	if w.ports == nil {
		p := &workspacePorts{}
		directory, err := filepath.EvalSymlinks(w.ProjectDir)
		if err == nil {
			p.packages, err = newModuleRoots(directory, w.Compiled).inspectModuleGoSources()
		}
		p.err = err
		w.ports = p
	}
	p := w.ports
	if p.err != nil || p.scene == w.Active && p.revision == w.Revision {
		return p
	}
	p.revision, p.scene = w.Revision, w.Active
	p.known = make(map[string]bool)
	p.outputs = map[string]moduleOutput{project.InputSource: {kind: "Input", payload: moduleAPI + ".Input"}}
	p.inputs = make(map[string]string)
	p.receivers = make(map[string][]string)
	scene := w.Scene().Compiled
	p.addBehavior("", ".", scene.Behavior)
	for i := range scene.Instances {
		instance := &scene.Instances[i]
		mod := &w.Compiled.Mods[instance.Mod]
		p.addBehavior(instance.ID, string(mod.ID), mod.Behavior)
	}
	p.sources = sortedWorkspaceKeys(p.outputs)
	for _, name := range sortedWorkspaceKeys(p.inputs) {
		payload := p.inputs[name]
		p.receivers[payload] = append(p.receivers[payload], name)
	}
	return p
}

func (p *workspacePorts) addBehavior(instance, directory, behavior string) {
	pkg := p.packages[directory]
	if pkg == nil || !pkg.types[behavior] {
		return
	}
	p.known[instance] = true
	prefix := instance
	if prefix != "" {
		prefix += "."
	}
	for name, output := range pkg.outputs[behavior] {
		if output.issue == "" && !strings.Contains(output.payload, "<unsupported>") {
			p.outputs[prefix+name] = output
		}
	}
	for name, method := range pkg.methods[behavior] {
		if ast.IsExported(name) && method.payload != "" && !strings.Contains(method.payload, "<unsupported>") {
			p.inputs[prefix+name] = method.payload
		}
	}
}

func (p *workspacePorts) knows(endpoint string) bool {
	instance, _, ok := strings.Cut(endpoint, ".")
	if !ok {
		instance = ""
	}
	return p.known[instance]
}

func (p *workspacePorts) check(from, to string) error {
	out, in := p.outputs[from], p.inputs[to]
	switch {
	case from != "" && out.payload == "" && p.knows(from):
		return fmt.Errorf("unknown output %q", from)
	case to != "" && in == "" && p.knows(to):
		return fmt.Errorf("no typed receiver %q", to)
	case out.payload != "" && in != "" && out.payload != in:
		return fmt.Errorf("%s sends %s but %s expects %s", from, p.shortType(out.payload), to, p.shortType(in))
	}
	return nil
}

func (p *workspacePorts) shortType(name string) string {
	name = strings.ReplaceAll(name, moduleAPI+".", "module.")
	if pkg := p.packages["."]; pkg != nil {
		name = strings.ReplaceAll(name, pkg.importPath+"/", "")
	}
	return name
}

func (a *ModuleEditor) connectionInspector(b *editorVNodeView, target DocumentID, links []compiler.ConnectionSpec) {
	a.section(b, "scene-connections", "Connections")
	b.open("div", "connections", "class", "content-fields")
	if len(links) > 0 {
		ports := a.Document.scenePorts()
		a.activeConnection = min(a.activeConnection, len(links)-1)
		manual := a.editConnectionNames || len(ports.known) == 0
		if ports.err != nil {
			b.text("p", "source-error", "Cannot read Go ports. "+ports.err.Error())
		}
		b.open("div", "port-tools", "class", "row")
		if len(ports.known) > 0 {
			label := "Edit names"
			if manual {
				label = "Choose ports"
			}
			b.button("connection-mode", label)
		}
		b.button("refresh-ports", "Refresh ports")
		b.close()
		// Only the selected row builds options. The other rows keep their form
		// fields so selecting a different connection never drops a draft.
		for i, link := range links {
			index := strconv.Itoa(i)
			path := "/connections/" + index
			b.open("div", path, "class", "connection-row")
			fromID, from := a.contentFieldValue(b, target, path+"/from", "string", link.From)
			toID, to := a.contentFieldValue(b, target, path+"/to", "string", link.To)
			output := ports.outputs[from]
			b.open("div", "summary", "class", "row")
			if i == a.activeConnection {
				b.text("div", "index", "Connection "+strconv.Itoa(i+1), "class", "muted")
			} else {
				label := from + " → " + to
				if from == "" || to == "" {
					label = "Complete connection " + strconv.Itoa(i+1)
				}
				b.button("edit-connection:"+index, label, "class", "connection-summary", "title", label)
			}
			detailRemoveButton(b, "remove:"+url.PathEscape(string(target))+"|"+path, "connection")
			b.close()
			if i == a.activeConnection {
				endpointField(b, fromID, "From", from, ports.sources, manual)
				endpointField(b, toID, "To", to, ports.receivers[output.payload], manual)
			}
			if err := ports.check(from, to); err != nil {
				b.text("p", "error", err.Error(), "role", "alert")
			} else if output.payload != "" && i == a.activeConnection {
				b.text("p", "type", output.kind+" · "+ports.shortType(output.payload), "class", "muted")
			}
			b.close()
		}
		if manual {
			b.text("p", "help", "Use instance.Output and instance.Method, a bare scene member, or $input as the source.")
		}
	}
	b.button("add:connection", "Add connection")
	b.close()
	a.sectionEnd(b)
}

func endpointField(b *editorVNodeView, id, label, current string, options []string, manual bool) {
	if manual {
		b.input(id, label, current)
		return
	}
	b.text("label", id, label, "for", id)
	b.open("select", id, "id", id)
	if len(options) == 0 {
		b.attr("disabled", "")
	}
	if current == "" {
		text := "Choose a port"
		if len(options) == 0 {
			text = "No matching receivers"
		}
		b.text("option", "placeholder", text, "value", current, "selected", "", "disabled", "")
	}
	matched := current == ""
	for _, name := range options {
		b.open("option", name, "value", name)
		if current == name {
			matched = true
			b.attr("selected", "")
		}
		b.content(name)
		b.close()
	}
	// Keep an unresolved draft visible even if a source edit narrows the list.
	if !matched {
		b.text("option", "unresolved", current, "value", current, "selected", "", "disabled", "")
	}
	b.close()
}

func (a *ModuleEditor) checkConnectionDrafts(patches []DocumentPatch) error {
	changed := false
	for _, patch := range patches {
		if patch.Pointer == "" || strings.HasPrefix(patch.Pointer, "/connections/") {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	scene := a.Document.Active
	target := sceneDocumentID(scene)
	for i, link := range a.viewScene(scene).Connections {
		path := "/connections/" + strconv.Itoa(i)
		if draft, ok := a.drafts[workspaceFieldID(target, path+"/from", "")]; ok {
			link.From = draft
		}
		if draft, ok := a.drafts[workspaceFieldID(target, path+"/to", "")]; ok {
			link.To = draft
		}
		if err := a.Document.scenePorts().check(link.From, link.To); err != nil {
			a.activeConnection = i
			return fmt.Errorf("%s: connections[%d]: %w", scene, i, err)
		}
	}
	return nil
}
