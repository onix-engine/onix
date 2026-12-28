package editor

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// Resolve source declarations only after all project files have been read.
// This also works before contracts/onix_generated.go has been generated.
// The index and syntax trees are discarded after producing the signatures.
type moduleSourceFile struct {
	pkg     *moduleGoPackage
	imports map[string]string
	types   map[string]*moduleSourceType
	path    string
}

type moduleSourceType struct {
	source       *moduleSourceFile
	spec         *ast.TypeSpec
	issue        string
	visiting     bool
	stateChecked bool
}

// A local package's declared name can differ from its directory. Resolve
// implicit imports once the scan has visited all packages.
type moduleSourceImport struct {
	aliases map[string]string
	path    string
	dir     string
}

type moduleSourceMethod struct {
	source      *moduleSourceFile
	signature   *ast.FuncType
	owner, name string
	pointer     bool
}

func (m moduleSourceMethod) inspect() {
	params := m.source.fields(m.signature.Params)
	results := m.source.fields(m.signature.Results)
	method := moduleGoMethod{
		file: m.source.path, pointer: m.pointer,
		signature: strings.Join(params, ",") + " -> " + strings.Join(results, ","),
	}
	if m.pointer && len(params) == 2 && params[0] == "*"+moduleAPI+".Context" && len(results) == 1 && results[0] == "error" {
		method.payload = params[1]
	}
	m.source.pkg.methods[m.owner][m.name] = method
}

func (f *moduleSourceFile) fields(list *ast.FieldList) []string {
	if list == nil {
		return nil
	}
	values := make([]string, 0, len(list.List))
	for _, field := range list.List {
		name := f.canonical(field.Type)
		for range max(1, len(field.Names)) {
			values = append(values, name)
		}
	}
	return values
}

func (f *moduleSourceFile) name(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		local := f.pkg.importPath + "." + e.Name
		if f.types[local] != nil {
			return local
		}
		switch e.Name {
		case "byte":
			return "uint8"
		case "rune":
			return "int32"
		case "any", "error", "string", "bool", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "float32", "float64", "complex64", "complex128":
			return e.Name
		}
		return local
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && f.imports[id.Name] != "" {
			name := f.imports[id.Name] + "." + e.Sel.Name
			if name == moduleAPI+".RenderOutputHandle" {
				return sceneOutputHandle
			}
			return name
		}
	}
	return ""
}

const sceneOutputHandle = "github.com/onix-engine/onix/scene.RenderOutputHandle"

func (f *moduleSourceFile) canonical(expr ast.Expr) string {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		name := f.name(e)
		if decl := f.types[name]; decl != nil && decl.spec.Assign.IsValid() {
			if decl.visiting {
				return "<unsupported>"
			}
			decl.visiting = true
			name = decl.source.canonical(decl.spec.Type)
			decl.visiting = false
		}
		if name != "" {
			return name
		}
	case *ast.StarExpr:
		return "*" + f.canonical(e.X)
	case *ast.IndexExpr:
		return f.canonical(e.X) + "[" + f.canonical(e.Index) + "]"
	case *ast.IndexListExpr:
		types := make([]string, len(e.Indices))
		for i, t := range e.Indices {
			types[i] = f.canonical(t)
		}
		return f.canonical(e.X) + "[" + strings.Join(types, ",") + "]"
	case *ast.ArrayType:
		if e.Len == nil {
			return "[]" + f.canonical(e.Elt)
		}
		if n, ok := e.Len.(*ast.BasicLit); ok && n.Kind == token.INT {
			if size, err := strconv.ParseUint(n.Value, 0, 64); err == nil {
				return "[" + strconv.FormatUint(size, 10) + "]" + f.canonical(e.Elt)
			}
		}
	case *ast.MapType:
		return "map[" + f.canonical(e.Key) + "]" + f.canonical(e.Value)
	case *ast.InterfaceType:
		if len(e.Methods.List) == 0 {
			return "any"
		}
	}
	return "<unsupported>"
}

// Only reject demonstrably invalid by-value snapshots. Imported types outside
// the project and instantiated generic types still get checked at binding time.
func (f *moduleSourceFile) stateIssue(expr ast.Expr) string {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		name := f.name(e)
		switch name {
		case "any", "error":
			return "contains an interface"
		case sceneOutputHandle, moduleAPI + ".TextRenderResult":
			return "contains a render output lease"
		}
		if decl := f.types[name]; decl != nil && !decl.visiting {
			if !decl.stateChecked {
				decl.visiting = true
				decl.issue = decl.source.stateIssue(decl.spec.Type)
				decl.visiting = false
				decl.stateChecked = true
			}
			return decl.issue
		}
	case *ast.InterfaceType:
		return "contains an interface"
	case *ast.FuncType, *ast.MapType:
		return "is not comparable"
	case *ast.ArrayType:
		if e.Len == nil {
			return "is not comparable"
		}
		return f.stateIssue(e.Elt)
	case *ast.StructType:
		for _, field := range e.Fields.List {
			if issue := f.stateIssue(field.Type); issue != "" {
				return issue
			}
		}
	}
	return ""
}
