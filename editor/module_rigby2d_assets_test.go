package editor

import "testing"

func TestModuleBuildRigby2DCollectsDeclaredFilesWithoutExportMetadata(t *testing.T) {
	directory := t.TempDir()
	moduleBuildFile(t, directory, "resources/project.json", `{"entry":"main.json","scenes":["main.json"]}`)
	moduleBuildFile(t, directory, "resources/scenes/main.json", `{"modules":[{"id":"actor","mod":"actor"}]}`)
	moduleBuildFile(t, directory, "actor/mod.json", `{"components":{"rigby2d":{"source":{"id":"actor","skeleton":"resources/actor.json","atlas":"resources/actor.atlas","texture":"resources/actor.png"}}}}`)
	moduleBuildFile(t, directory, "actor/resources/actor.json", `{"skeleton":{"spine":"3.8","images":"../authoring/images/","audio":"C:/Rigby2D/examples"},"slots":[{"name":"skin/head.png"}]}`)
	moduleBuildFile(t, directory, "actor/resources/actor.atlas", "actor.png\nsize: 32,32\nregion/head.png\n  size: 32,32\n")
	moduleBuildFile(t, directory, "actor/resources/actor.png", "texture")
	build, err := collectModuleBuild(directory, BuildModeDebug)
	if err != nil {
		t.Fatal(err)
	}
	files := build.files
	if len(files) != 3 {
		t.Fatal("unexpected export dependencies", files)
	}
	for _, name := range []string{"actor/resources/actor.json", "actor/resources/actor.atlas", "actor/resources/actor.png"} {
		if _, ok := files[name]; !ok {
			t.Fatal("missing declared dependency", name)
		}
	}
}
