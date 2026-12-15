package editor

import "github.com/onix-engine/onix/resource"

const runtimeResourceImport = "github.com/onix-engine/onix/resource"

func (layout projectBuildLayout) buildTags() []string {
	tags := layout.omitted.buildTags(layout.Backend)
	switch layout.Platform {
	case BuildPlatformWeChat, BuildPlatformHarmonyOS:
		tags = append(tags, string(layout.Platform))
	}
	return tags
}

// Deployments and libraries using the default manager opt in via dynamicPackages.
func (layout projectBuildLayout) usesBasePackage(catalog resource.Catalog, mode BuildMode) bool {
	return mode == BuildModeRelease && !layout.omitted.dynamicPackages &&
		len(catalog.Packages) == 1 && catalog.Packages[0].Name == resource.BasePackage
}
