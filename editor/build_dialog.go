package editor

import (
	"path/filepath"

	editoricons "github.com/onix-engine/onix/editor/resources/images/icons"
)

const (
	buildAppNameField       = "build.app-name"
	buildJavaPackageField   = "build.java-package"
	buildAndroidMinSDKField = "build.android-min-sdk"
	buildAndroidSDKField    = "build.android-sdk"
	buildAndroidNDKField    = "build.android-ndk"
	buildHarmonyBundleField = "build.harmony-bundle"
	buildHarmonyToolsField  = "build.harmony-tools"
	buildHarmonyGoField     = "build.harmony-go"
	buildWebTitleField      = "build.web-title"
	buildWeChatAppIDField   = "build.wechat-app-id"
)

type buildResult struct {
	err       error
	artifact  string
	outputDir string
}

func buildPlatforms() []BuildPlatform {
	return []BuildPlatform{BuildPlatformWindows, BuildPlatformMacOS, BuildPlatformLinux, BuildPlatformAndroid, BuildPlatformIOS, BuildPlatformHarmonyOS, BuildPlatformWeb, BuildPlatformWeChat}
}

func buildPlatformLabel(platform BuildPlatform) string {
	switch platform {
	case BuildPlatformWindows:
		return "Windows"
	case BuildPlatformMacOS:
		return "macOS"
	case BuildPlatformLinux:
		return "Linux"
	case BuildPlatformAndroid:
		return "Android"
	case BuildPlatformIOS:
		return "iOS"
	case BuildPlatformHarmonyOS:
		return "HarmonyOS"
	case BuildPlatformWeb:
		return "Web"
	case BuildPlatformWeChat:
		return "WeChat"
	default:
		return string(platform)
	}
}

func buildPlatformIcon(platform BuildPlatform) editoricons.Name {
	switch platform {
	case BuildPlatformWindows:
		return editoricons.Windows
	case BuildPlatformMacOS:
		return editoricons.MacOS
	case BuildPlatformLinux:
		return editoricons.Linux
	case BuildPlatformAndroid:
		return editoricons.Android
	case BuildPlatformIOS:
		return editoricons.IOS
	case BuildPlatformHarmonyOS:
		return editoricons.HarmonyOS
	case BuildPlatformWeb:
		return editoricons.Web
	case BuildPlatformWeChat:
		return editoricons.WeChat
	default:
		return ""
	}
}

func buildPackageFormatLabel(format BuildPackageFormat) string {
	switch format {
	case BuildPackagePortable:
		return "Portable"
	case BuildPackageApp:
		return "App Bundle"
	case BuildPackageDMG:
		return "DMG"
	case BuildPackageMSI:
		return "MSI"
	case BuildPackageHAP:
		return "HAP"
	case BuildPackageProject:
		return "DevEco Project"
	default:
		return string(format)
	}
}

func buildModeLabel(mode BuildMode) string {
	if mode == BuildModeRelease {
		return "Release"
	}
	return "Debug"
}

func buildArchitectureLabel(architecture BuildArchitecture) string {
	switch architecture {
	case BuildArchitectureUniversal:
		return "Universal"
	case BuildArchitectureAMD64:
		return "Intel"
	case BuildArchitectureARM64:
		return "Apple Silicon"
	default:
		return string(architecture)
	}
}

type buildOutputKey struct {
	ProjectDir    string
	Platform      BuildPlatform
	Mode          BuildMode
	PackageFormat BuildPackageFormat
	ResourcesOnly bool
}

func (options *BuildOptions) outputKey() buildOutputKey {
	return buildOutputKey{options.ProjectDir, options.Platform, options.Mode, options.PackageFormat, options.ResourcesOnly}
}

func (options BuildOptions) outputDir() string {
	return options.outputKey().path()
}

func (options buildOutputKey) path() string {
	if options.ResourcesOnly {
		return filepath.Join(options.ProjectDir, buildOutputDirName, "resources", string(options.Platform)+"-"+string(options.Mode))
	}
	dir := filepath.Join(options.ProjectDir, buildOutputDirName, string(options.Platform))
	if options.Platform == BuildPlatformHarmonyOS && options.PackageFormat != BuildPackageProject {
		return filepath.Join(dir, harmonyHAPDir)
	}
	return dir
}
