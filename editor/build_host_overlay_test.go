package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	onixproject "github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
)

func TestApplyHostOverlayNoDirectory(t *testing.T) {
	project := t.TempDir()
	host := t.TempDir()
	if err := applyHostOverlay(project, "android", host, map[string]string{}); err != nil {
		t.Fatalf("missing overlay must be a no-op: %v", err)
	}
	entries, err := os.ReadDir(host)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("host dir must stay untouched, got %d entries", len(entries))
	}
}

func TestApplyHostOverlayWritesFilesAndVars(t *testing.T) {
	project := t.TempDir()
	host := t.TempDir()
	source := filepath.Join(project, hostOverlayDir, "android", "app", "src", "__JAVA_PACKAGE_PATH__")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "Host.java"), []byte("package __JAVA_PACKAGE__;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vars := androidTemplateVars(androidProjectConfig{
		JavaPackage:     "dev.onix.app",
		JavaPackagePath: filepath.Join("dev", "onix", "app"),
	})
	if err := applyHostOverlay(project, "android", host, vars); err != nil {
		t.Fatal(err)
	}
	// The template variable must be applied to the path as well as contents,
	// otherwise the placeholder directory leaks into the generated project.
	target := filepath.Join(host, "app", "src", "dev", "onix", "app", "Host.java")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected %s: %v", target, err)
	}
	if string(data) != "package dev.onix.app;\n" {
		t.Fatalf("unexpected contents %q", data)
	}
	if _, err := os.Stat(filepath.Join(host, "app", "src", "__JAVA_PACKAGE_PATH__")); err == nil {
		t.Fatal("placeholder directory must not be created")
	}
}

func TestApplyHostOverlayRejectsEscapingSymlink(t *testing.T) {
	project := t.TempDir()
	host := t.TempDir()
	root := filepath.Join(project, hostOverlayDir, "android")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := applyHostOverlay(project, "android", host, map[string]string{}); err == nil {
		t.Fatal("expected an error for a symlink escaping the overlay root")
	}
}

func TestApplyHostOverlayRejectsFileRoot(t *testing.T) {
	project := t.TempDir()
	host := t.TempDir()
	root := filepath.Join(project, hostOverlayDir, "ios")
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := applyHostOverlay(project, "ios", host, map[string]string{}); err == nil {
		t.Fatal("expected an error when the overlay root is a file")
	}
}

func TestApplyHostOverlayRejectsInvalidDestination(t *testing.T) {
	project := t.TempDir()
	parent := t.TempDir()
	host := filepath.Join(parent, "host")
	if err := os.Mkdir(host, 0o755); err != nil {
		t.Fatal(err)
	}
	writeBuildTestFile(t, filepath.Join(project, hostOverlayDir, "ios", "__APP_NAME__"), "overlay")
	outside := filepath.Join(parent, "outside")
	for _, name := range []string{filepath.Join("..", "outside"), outside, "."} {
		err := applyHostOverlay(project, BuildPlatformIOS, host, map[string]string{"__APP_NAME__": name})
		if err == nil || !strings.Contains(err.Error(), "invalid destination") {
			t.Fatalf("expected invalid destination for %q, got %v", name, err)
		}
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("unexpected output outside the host directory: %v", err)
	}
}

func TestApplyHostOverlayRejectsEscapingDestinationSymlink(t *testing.T) {
	project, host, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeBuildTestFile(t, filepath.Join(project, hostOverlayDir, "ios", "Assets", "extra.txt"), "overlay")
	if err := os.Symlink(outside, filepath.Join(host, "Assets")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := applyHostOverlay(project, BuildPlatformIOS, host, nil); err == nil {
		t.Fatal("expected an error for a destination symlink escaping the generated host")
	}
	if _, err := os.Stat(filepath.Join(outside, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected output outside the host directory: %v", err)
	}
}

func TestApplyHostOverlayRejectsAndroidGeneratedFiles(t *testing.T) {
	for _, name := range []string{
		androidLocalPropertiesName,
		strings.ToUpper(androidOnixLocalPropertiesName),
		androidStagedAppDir + "/main.go",
		androidStagedNativeDir + "/main.go",
		androidJNILibDir + "/libonix.so",
		androidJNILibDir + "/libonix.h",
	} {
		t.Run(name, func(t *testing.T) {
			project, host := t.TempDir(), t.TempDir()
			writeBuildTestFile(t, filepath.Join(project, hostOverlayDir, "android", filepath.FromSlash(name)), "overlay")
			err := applyHostOverlay(project, BuildPlatformAndroid, host, nil)
			if err == nil || !strings.Contains(err.Error(), "generated by Onix") {
				t.Fatalf("expected generated file error, got %v", err)
			}
		})
	}
}

func TestGenerateMobileProjectsApplyHostOverlayAfterIcons(t *testing.T) {
	for _, platform := range []BuildPlatform{BuildPlatformAndroid, BuildPlatformIOS} {
		t.Run(string(platform), func(t *testing.T) {
			project, host, native := t.TempDir(), t.TempDir(), t.TempDir()
			iconPath := filepath.Join("Assets.xcassets", "AppIcon.appiconset", "icon-40.png")
			if platform == BuildPlatformAndroid {
				iconPath = filepath.Join("app", "src", "main", "res", "mipmap-mdpi", "ic_launcher.png")
			}
			writeBuildTestFile(t, filepath.Join(project, hostOverlayDir, string(platform), iconPath), "custom icon")
			if platform == BuildPlatformAndroid {
				config := androidProjectConfig{
					HostDir: host, NativePkgDir: native, SDKPath: t.TempDir(),
					JavaPackage: "dev.onix.my_app", JavaPackagePath: filepath.Join("dev", "onix", "my_app"),
				}
				writeBuildTestFile(t, filepath.Join(project, hostOverlayDir, "android", "jni.txt"), "__JNI_PACKAGE_PREFIX__Custom")
				if err := generateAndroidProject(config, render.BackendVulkan, project, onixproject.ProjectSpec{}); err != nil {
					t.Fatal(err)
				}
				prefix, err := os.ReadFile(filepath.Join(host, "jni.txt"))
				if err != nil || string(prefix) != "Java_dev_onix_my_1app_Custom" {
					t.Fatalf("unexpected custom JNI symbol %q: %v", prefix, err)
				}
			} else if err := generateIOSProject(iosProjectConfig{HostDir: host, NativePkgDir: native}, project, onixproject.ProjectSpec{}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(host, iconPath))
			if err != nil || string(data) != "custom icon" {
				t.Fatalf("custom icon did not survive host generation: %v", err)
			}
		})
	}
}
