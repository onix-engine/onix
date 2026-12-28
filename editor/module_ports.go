package editor

import (
	"fmt"
	"go/ast"
	"strings"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
)

type moduleOutput struct {
	kind, payload, file, issue string
}

func (f *moduleSourceFile) output(expr ast.Expr) (moduleOutput, bool) {
	expr = ast.Unparen(expr)
	if decl := f.types[f.name(expr)]; decl != nil && decl.spec.Assign.IsValid() && !decl.visiting {
		decl.visiting = true
		out, ok := decl.source.output(decl.spec.Type)
		decl.visiting = false
		return out, ok
	}
	generic, ok := expr.(*ast.IndexExpr)
	if !ok {
		return moduleOutput{}, false
	}
	kind := f.canonical(generic.X)
	if kind != moduleAPI+".Out" && kind != moduleAPI+".State" {
		return moduleOutput{}, false
	}
	output := moduleOutput{kind: strings.TrimPrefix(kind, moduleAPI+"."), payload: f.canonical(generic.Index)}
	if output.kind == "State" {
		output.issue = f.stateIssue(generic.Index)
	}
	return output, true
}

func (decl *moduleSourceType) inspectOutputs() {
	pkg, owner := decl.source.pkg, decl.spec.Name.Name
	for _, field := range decl.spec.Type.(*ast.StructType).Fields.List {
		output, ok := decl.source.output(field.Type)
		if !ok {
			continue
		}
		output.file = decl.source.path
		for _, name := range field.Names {
			if !name.IsExported() {
				continue
			}
			if pkg.outputs == nil {
				pkg.outputs = make(map[string]map[string]moduleOutput)
			}
			if pkg.outputs[owner] == nil {
				pkg.outputs[owner] = make(map[string]moduleOutput)
			}
			pkg.outputs[owner][name.Name] = output
		}
	}
}

// Connections are checked against the actual behavior used by each endpoint.
// Modules only need imports for their own payloads, even across Go packages.
func bindModuleConnections(build *compiler.BuildInputs, behaviors []moduleBehavior) error {
	mods := make(map[project.ModID]*moduleBehavior)
	scenes := make(map[project.SceneID]*moduleBehavior)
	for i := range behaviors {
		b := &behaviors[i]
		if b.scene {
			scenes[project.SceneID(b.id)] = b
		} else {
			mods[project.ModID(b.id)] = b
		}
	}
	for i := range build.Scenes {
		s := &build.Scenes[i]
		behavior := func(index int32) *moduleBehavior {
			if index == -1 {
				return scenes[s.ID]
			}
			return mods[build.Mods[s.Instances[index].Mod].ID]
		}
		for j, link := range s.Connections {
			payload := moduleAPI + ".Input"
			if link.Output != project.InputSource {
				b := behavior(link.Source)
				output, ok := b.pkg.outputs[b.typeName][link.Output]
				if !ok {
					return fmt.Errorf("%s: connections[%d].from: %s.%s must be an exported module.Out[T] or module.State[T] field in %s", s.ID, j, b.typeName, link.Output, b.file)
				}
				payload = output.payload
				if strings.Contains(payload, "<unsupported>") {
					return fmt.Errorf("%s: connections[%d].from: use a named payload type for %s.%s", s.ID, j, b.typeName, link.Output)
				}
			}
			b := behavior(link.Target)
			method, ok := b.pkg.methods[b.typeName][link.Input]
			if !ok {
				return fmt.Errorf("%s: connections[%d].to: missing method %s.%s in %s", s.ID, j, b.typeName, link.Input, b.file)
			}
			if method.payload != payload {
				want := "*" + moduleAPI + ".Context," + payload + " -> error"
				return fmt.Errorf("%s: connections[%d].to: %s: expected (*%s).%s(%s), got %s", s.ID, j, method.file, b.typeName, link.Input, want, method.signature)
			}
			if b.inputs == nil {
				b.inputs = make(map[string]bool)
			}
			b.inputs[link.Input] = true
		}
	}
	return nil
}

func (b moduleBehavior) writePorts(body *strings.Builder, typeName string) {
	outputs := b.pkg.outputs[b.typeName]
	if len(outputs) == 0 && len(b.inputs) == 0 {
		return
	}
	fmt.Fprintf(body, "Ports: func(p *module.Ports, m *%s) {\n", typeName)
	for _, name := range sortedWorkspaceKeys(outputs) {
		fmt.Fprintf(body, "p.%s(%q, &m.%s)\n", outputs[name].kind, name, name)
	}
	for _, name := range sortedWorkspaceKeys(b.inputs) {
		fmt.Fprintf(body, "if p.HasInput(%[1]q) { p.In(%[1]q, m.%[1]s) }\n", name)
	}
	body.WriteString("},\n")
}
