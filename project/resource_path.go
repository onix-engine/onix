package project

import (
	"errors"
	iofs "io/fs"
	pathpkg "path"
	"strconv"
	"strings"
)

type resourcePathScope interface {
	allowParent() bool
}

type sharedResourcePath struct{}

func (sharedResourcePath) allowParent() bool { return true }

type localResourcePath struct{}

func (localResourcePath) allowParent() bool { return false }

// NormalizeResourcePath validates and canonicalizes a project-relative file
// reference. Parent segments are retained so projects mounted below an fs.FS
// root can share repository resources; ResolveResourcePath enforces that root.
func NormalizeResourcePath(value string) (string, error) {
	return normalizeResourcePath[sharedResourcePath](value)
}

// NormalizeLocalResourcePath validates a file reference that cannot contain
// parent segments.
func NormalizeLocalResourcePath(value string) (string, error) {
	return normalizeResourcePath[localResourcePath](value)
}

// ResolveResourcePath resolves a project-relative file reference without
// allowing it to escape the mounted resource source.
func ResolveResourcePath(baseDir, value string) (string, error) {
	normalized, err := NormalizeResourcePath(value)
	if err != nil {
		return "", err
	}
	resolved := pathpkg.Clean(pathpkg.Join(baseDir, normalized))
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") || !iofs.ValidPath(resolved) {
		return "", errors.New("resource path " + strconv.Quote(value) + " escapes the resource source")
	}
	return resolved, nil
}

func normalizeResourcePath[T resourcePathScope](value string) (string, error) {
	original := value
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("resource path is required")
	}
	if strings.ContainsRune(value, '\\') {
		return "", errors.New("resource path " + strconv.Quote(original) + " must use forward slashes")
	}
	if pathpkg.IsAbs(value) || windowsDrivePath(value) {
		return "", errors.New("resource path " + strconv.Quote(original) + " must be relative")
	}
	if strings.Contains(value, "://") {
		return "", errors.New("resource path " + strconv.Quote(original) + " must reference a file")
	}

	normalized := pathpkg.Clean(value)
	if normalized == "." || normalized == ".." {
		return "", errors.New("resource path " + strconv.Quote(original) + " must reference a file")
	}
	var scope T
	if !scope.allowParent() && strings.HasPrefix(normalized, "../") {
		return "", errors.New("resource path " + strconv.Quote(original) + " must stay within its directory")
	}
	validatable := normalized
	for strings.HasPrefix(validatable, "../") {
		validatable = strings.TrimPrefix(validatable, "../")
	}
	if validatable == "" || !iofs.ValidPath(validatable) {
		return "", errors.New("resource path " + strconv.Quote(original) + " is invalid")
	}
	return normalized, nil
}

func windowsDrivePath(value string) bool {
	return len(value) >= 2 && value[1] == ':' && (value[0] >= 'A' && value[0] <= 'Z' || value[0] >= 'a' && value[0] <= 'z')
}

// ScenePath resolves a scene ID to its authored file, relative to the project.
func ScenePath(id SceneID) string { return pathpkg.Join(SceneDirectory, string(id)) }

func NormalizeModPath(id ModID) (ModID, error) {
	value := string(id)
	if !iofs.ValidPath(value) || value == "." || strings.ContainsAny(value, `\:`) {
		return "", errors.New("module path " + strconv.Quote(string(id)) + " must stay within the project")
	}
	return id, nil
}

func validModFile(file string) bool {
	return file != "." && iofs.ValidPath(file) && !strings.ContainsAny(file, `\:`)
}

// ResolveModResourcePath accepts arbitrary module-owned folder layouts.
// File references cannot escape a module and are never resolved at project scope.
func ResolveModResourcePath(id ModID, file string) (string, error) {
	if _, err := NormalizeModPath(id); err != nil {
		return "", err
	}
	if !validModFile(file) {
		return "", errors.New("resource path " + strconv.Quote(file) + " must stay within module " + strconv.Quote(string(id)))
	}
	return pathpkg.Join(string(id), file), nil
}
