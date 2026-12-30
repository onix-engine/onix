package editor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/render"
)

const (
	harmonyRawDir  = "entry/src/main/resources/rawfile"
	harmonyLibrary = "entry/libs/arm64-v8a/libonix.so"
	harmonyHAPDir  = "entry/build/default/outputs/default"
)

// Resource packages can be hard links to the build cache.
func isReservedHarmonyHostPath(target string) bool {
	const resources = harmonyRawDir + "/resources"
	path := filepath.ToSlash(target)
	if strings.EqualFold(path, harmonyLibrary) {
		return true
	}
	return len(path) >= len(resources) && strings.EqualFold(path[:len(resources)], resources) &&
		(len(path) == len(resources) || path[len(resources)] == '/')
}

var harmonyBundlePattern = regexp.MustCompile(`^[a-zA-Z]([a-zA-Z0-9_]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9_]*[a-zA-Z0-9])?){2,}$`)

func (build *moduleBuild) buildHarmonyOS(root string, options BuildOptions) (string, error) {
	name := strings.TrimSpace(options.AppName)
	if name == "" {
		return "", fmt.Errorf("HarmonyOS app name cannot be empty")
	}
	bundle := options.HarmonyBundleName
	if len(bundle) < 7 || len(bundle) > 128 || !harmonyBundlePattern.MatchString(bundle) {
		return "", fmt.Errorf("invalid HarmonyOS bundle name %q: use a reverse domain such as com.example.game (7-128 bytes)", bundle)
	}
	icon, err := loadBuildIcon(options.ProjectDir, build.inputs.Spec.Window.Icon)
	if err != nil {
		return "", err
	}
	pkg := "main"
	native := options.Backend == render.BackendVulkan
	if native {
		pkg = ""
	}
	layout, err := newProjectBuildLayout(root, options.ProjectDir, options.Platform, pkg)
	if err != nil {
		return "", err
	}
	layout.Backend = options.Backend
	var tools harmonyTools
	if options.PackageFormat == BuildPackageHAP || native {
		tools, err = resolveHarmonyTools(root, options.HarmonyTools)
		if err != nil {
			return "", err
		}
	}
	if native {
		if err := tools.configureNative(root, options.HarmonyGoRoot); err != nil {
			return "", err
		}
	}
	if err := layout.resetOutput(); err != nil {
		return "", err
	}
	vars := map[string]string{"__APP_NAME__": jsonStringContent(name), "__BUNDLE_NAME__": bundle}
	launchTemplateVars(vars, &build.inputs.Spec)
	if err := copyTemplateDir("templates/harmonyos/host", layout.BaseDir, vars, true); err != nil {
		return "", err
	}
	if err := icon.writePNG(filepath.Join(layout.BaseDir, "AppScope", "resources", "base", "media", "app_icon.png"), 512); err != nil {
		return "", err
	}
	if native {
		if err := tools.buildNative(root, layout, options, build); err != nil {
			return "", err
		}
	} else {
		if err := copyTemplateDir("templates/harmonyos/arkweb", layout.BaseDir, vars, true); err != nil {
			return "", err
		}
		options.WebTitle = name
		layout.ResourceDir = filepath.Join(layout.BaseDir, harmonyRawDir, "resources")
		if _, err := build.buildWASMContent(root, layout, options, icon); err != nil {
			return "", err
		}
	}
	if err := applyHostOverlay(layout.ProjectDir, layout.Platform, layout.BaseDir, vars); err != nil {
		return "", err
	}
	if options.PackageFormat == BuildPackageProject {
		return layout.BaseDir, nil
	}
	return tools.assembleHAP(layout.BaseDir, options)
}

type harmonyTools struct {
	sdk       string
	goCommand string
	ohpm      string
	hvigor    string
	goEnv     []string
	env       []string
}

func cachedHarmonyTool(name, executable string) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(cache, "onix", "harmonyos", name)
	if _, err := exec.LookPath(filepath.Join(dir, "bin", executable)); err != nil {
		return ""
	}
	return dir
}

func defaultHarmonyToolsDir() string {
	if sdk := os.Getenv("DEVECO_SDK_HOME"); sdk != "" {
		parent := filepath.Dir(filepath.Clean(sdk))
		if _, err := exec.LookPath(filepath.Join(parent, "bin", "hvigorw")); err == nil {
			return parent
		}
	}
	// A PATH installation can have hvigorw and ohpm in separate directories.
	if _, err := exec.LookPath("hvigorw"); err == nil {
		return ""
	}
	return cachedHarmonyTool("command-line-tools", "hvigorw")
}

func defaultHarmonyGoRoot() string {
	if dir := strings.TrimSpace(os.Getenv("ONIX_HARMONY_GOROOT")); dir != "" {
		return dir
	}
	return cachedHarmonyTool("go-hmos", "go")
}

func resolveHarmonyTools(root, override string) (harmonyTools, error) {
	dir := strings.TrimSpace(override)
	if dir == "" {
		dir = defaultHarmonyToolsDir()
	} else {
		var err error
		dir, err = resolveOverrideDir(root, dir, "HarmonyOS Command Line Tools")
		if err != nil {
			return harmonyTools{}, err
		}
	}
	find := func(name string) (string, error) {
		if dir != "" {
			name = filepath.Join(dir, "bin", name)
		}
		path, err := exec.LookPath(name)
		if err != nil {
			return "", fmt.Errorf("HarmonyOS: %w. Choose the HarmonyOS Command Line Tools folder containing bin and sdk, or set -harmony-tools", err)
		}
		return path, nil
	}
	hvigor, err := find("hvigorw")
	if err != nil {
		return harmonyTools{}, err
	}
	ohpm, err := find("ohpm")
	if err != nil {
		return harmonyTools{}, err
	}
	env := os.Environ()
	if dir == "" {
		dir = filepath.Dir(filepath.Dir(hvigor))
	}
	sdk := filepath.Join(dir, "sdk")
	if stat, err := os.Stat(sdk); err == nil && stat.IsDir() {
		env = setEnvironmentValue(env, "DEVECO_SDK_HOME", sdk)
	} else if sdk = os.Getenv("DEVECO_SDK_HOME"); sdk == "" {
		return harmonyTools{}, fmt.Errorf("missing HarmonyOS SDK in %s: set DEVECO_SDK_HOME", dir)
	}
	paths := []string{filepath.Dir(hvigor), filepath.Join(dir, "tool", "node", "bin"), os.Getenv("PATH")}
	env = setEnvironmentValue(env, "PATH", strings.Join(paths, string(os.PathListSeparator)))
	return harmonyTools{sdk: sdk, env: env, ohpm: ohpm, hvigor: hvigor}, nil
}

func (tools harmonyTools) assembleHAP(dir string, options BuildOptions) (string, error) {
	reportBuildActivity(options.Progress, "Packaging HarmonyOS application...", .9)
	if err := runCommandWithProgress(options.Progress, dir, tools.env, tools.ohpm, "install"); err != nil {
		return "", err
	}
	if err := runCommandWithProgress(options.Progress, dir, tools.env, tools.hvigor, "assembleHap", "--mode", "module",
		"-p", "product=default", "-p", "module=entry@default", "-p", "buildMode="+string(options.Mode), "--no-daemon"); err != nil {
		return "", err
	}
	output := filepath.Join(dir, harmonyHAPDir)
	for _, file := range []string{"entry-default-signed.hap", "entry-default-unsigned.hap"} {
		if path := filepath.Join(output, file); isRegularFile(path) {
			return path, nil
		}
	}
	return "", fmt.Errorf("hvigor did not produce an entry HAP in %s", output)
}

// OpenHarmony's loader needs dynamic TLS for dlopen. Use an OpenHarmony Go
// toolchain instead of targeting the Linux ABI with an OHOS compiler.
func (tools *harmonyTools) configureNative(root, goRoot string) error {
	ndk := filepath.Join(tools.sdk, "default", "openharmony", "native")
	bin := filepath.Join(ndk, "llvm", "bin")
	cc, cxx := filepath.Join(bin, hostExecutableName("clang")), filepath.Join(bin, hostExecutableName("clang++"))
	for _, path := range []string{cc, cxx, filepath.Join(ndk, "sysroot/usr/include/vulkan/vulkan_ohos.h")} {
		if !isRegularFile(path) {
			return fmt.Errorf("incomplete HarmonyOS native SDK: missing %s", path)
		}
	}
	goRoot = strings.TrimSpace(goRoot)
	if goRoot == "" {
		goRoot = defaultHarmonyGoRoot()
	}
	if goRoot == "" {
		return fmt.Errorf("native HarmonyOS builds require an OpenHarmony Go toolchain. Choose OpenHarmony Go Root or set ONIX_HARMONY_GOROOT or -harmony-go")
	}
	dir, err := resolveOverrideDir(root, goRoot, "OpenHarmony Go")
	if err != nil {
		return err
	}
	command, err := exec.LookPath(filepath.Join(dir, "bin", "go"))
	if err != nil {
		return fmt.Errorf("OpenHarmony Go: %w", err)
	}
	// Pass the target directly so SDK directories with spaces also work.
	target := " --target=aarch64-linux-ohos -D__MUSL__ " + strconv.Quote("--sysroot="+filepath.ToSlash(filepath.Join(ndk, "sysroot")))
	env := setEnvironmentValue(tools.env, "GOROOT", dir)
	env = append(env, "GOTOOLCHAIN=local", "GOOS=openharmony", "GOARCH=arm64", "CGO_ENABLED=1",
		"CC="+strconv.Quote(filepath.ToSlash(cc))+target, "CXX="+strconv.Quote(filepath.ToSlash(cxx))+target,
		"CGO_CFLAGS=-O2 "+strconv.Quote("-I"+filepath.ToSlash(filepath.Join(ndk, "sysroot/usr/include/vulkan"))),
		"CGO_LDFLAGS=-Wl,-soname,libonix.so -static-libstdc++", "CGO_CXXFLAGS=-O2 -fno-exceptions -fno-rtti")
	check := exec.Command(command, "tool", "dist", "list")
	check.Env = env
	out, err := check.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "openharmony/arm64") {
		return fmt.Errorf("%s must support GOOS=openharmony GOARCH=arm64", command)
	}
	tools.goCommand, tools.goEnv = command, env
	return nil
}

func (tools harmonyTools) buildNative(root string, layout projectBuildLayout, options BuildOptions, build *moduleBuild) (resultErr error) {
	if err := copyTemplateDir("templates/harmonyos/vulkan", layout.BaseDir, nil, true); err != nil {
		return err
	}
	nativeDir := filepath.Join(layout.BaseDir, "native")
	defer func() {
		resultErr = errors.Join(resultErr, os.RemoveAll(nativeDir), cleanupResourceOverlay(layout))
	}()
	if err := syncProjectAppPackage(layout); err != nil {
		return err
	}
	if err := build.prepareEmbeddedProjectResources(root, &layout, options.Mode, resourceBuildProgress(options.Progress)); err != nil {
		return err
	}
	_, app, err := resolveGoPackagePath(root, layout.AppPkg)
	if err != nil {
		return err
	}
	if err := copyTemplateDir("templates/harmonyos/native", nativeDir, map[string]string{"__APP_IMPORT_PATH__": app}, true); err != nil {
		return err
	}
	lib := filepath.Join(layout.BaseDir, harmonyLibrary)
	if err := os.MkdirAll(filepath.Dir(lib), 0o755); err != nil {
		return err
	}
	// The Go linker emits a C header alongside the library. Keep it in staging.
	staged := filepath.Join(nativeDir, "libonix.so")
	args := []string{"build", "-buildvcs=false", "-buildmode=c-shared", "-trimpath"}
	args = appendBuildFlags(args, options.Mode, layout.buildTags()...)
	args = append(args, "-overlay", layout.OverlayPath, "-o", staged, layout.NativePkg)
	if err := runCommandWithProgress(options.Progress, root, tools.goEnv, tools.goCommand, args...); err != nil {
		return err
	}
	return os.Rename(staged, lib)
}
