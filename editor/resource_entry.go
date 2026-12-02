package editor

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/resource"
)

const runtimeResourceImport = "github.com/onix-engine/onix/resource"

// A project can replace its catalog at deployment or access the default manager
// from an imported library. Inspect the target's Go dependencies before
// specializing its generated entry. An incomplete dependency graph uses the
// general entry.
func (layout projectBuildLayout) usesBasePackage(catalog resource.Catalog, mode BuildMode) bool {
	if mode != BuildModeRelease || layout.omitted.dynamicPackages || len(catalog.Packages) != 1 || catalog.Packages[0].Name != resource.BasePackage {
		return false
	}
	target := string(layout.Platform)
	arches := []string{runtime.GOARCH}
	tags := layout.omitted.buildTags(layout.Backend)
	cgo := "1"
	switch layout.Platform {
	case BuildPlatformMacOS:
		target = "darwin"
		arches = []string{"arm64", "amd64"}
	case BuildPlatformIOS, BuildPlatformAndroid:
		arches = []string{"arm64"}
	case BuildPlatformWeb, BuildPlatformWeChat:
		target = "js"
		arches = []string{"wasm"}
		cgo = "0"
		if layout.Platform == BuildPlatformWeChat {
			tags = append(tags, "wechat")
		}
	}
	// Only packages directly importing resource can name its exported functions.
	const files = `{{range .Imports}}{{if eq . "github.com/onix-engine/onix/resource"}}{{range $.GoFiles}}{{printf "%s/%s\n" $.Dir .}}{{end}}{{range $.CgoFiles}}{{printf "%s/%s\n" $.Dir .}}{{end}}{{end}}{{end}}`
	args := appendBuildTags([]string{"list", "-deps", "-f", files}, mode, tags...)
	for _, arch := range arches {
		cmd := exec.Command("go", append(args, ".")...)
		cmd.Dir = layout.ProjectDir
		cmd.Env = append(os.Environ(), "GOOS="+target, "GOARCH="+arch, "CGO_ENABLED="+cgo)
		output, err := cmd.Output()
		if err != nil {
			return false
		}
		for name := range strings.SplitSeq(strings.TrimSpace(string(output)), "\n") {
			if name == "" {
				continue
			}
			data, err := os.ReadFile(filepath.Clean(name))
			if err != nil || usesDefaultPackageAPI(data) {
				return false
			}
		}
	}
	return true
}

func usesDefaultPackageAPI(data []byte) bool {
	if !bytes.Contains(data, []byte("Manager")) && !bytes.Contains(data, []byte("LoadDefaultPackage")) && !bytes.Contains(data, []byte("MountDefaultPackage")) {
		return false
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", data, parser.SkipObjectResolution)
	if err != nil {
		return true
	}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != runtimeResourceImport {
			continue
		}
		alias := "resource"
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		for n := range ast.Preorder(file) {
			var name string
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == alias {
					name = sel.Sel.Name
				}
			} else if id, ok := n.(*ast.Ident); ok && alias == "." {
				name = id.Name
			}
			switch name {
			case "Manager", "DefaultManager", "LoadDefaultPackage", "MountDefaultPackage":
				return true
			}
		}
	}
	return false
}
