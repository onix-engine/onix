package project

import (
	"errors"
	"io/fs"
	"slices"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/resource"
)

const ModulePlanFile = "resources/modules.bin"

// MarshalModulePlan is build-time work. The binary retains resolved indices,
// typed slot defaults and behavior entries for every registered scene.
func MarshalModulePlan(plan *ProjectPlan) ([]byte, error) {
	if plan == nil {
		return nil, errors.New("module project plan is nil")
	}
	// Project compilation also serves the editor, which needs the source
	// trees. Only copy the slices whose headers we change for publication.
	runtime := *plan
	runtime.Scenes = slices.Clone(plan.Scenes)
	for i := range runtime.Scenes {
		runtime.Scenes[i].Spec.Modules = nil
	}
	runtime.Mods = slices.Clone(plan.Mods)
	for i := range runtime.Mods {
		runtime.Mods[i].Spec.Elements = nil
		runtime.Mods[i].Spec.Slots = nil
	}
	return typedbin.Marshal(runtime)
}

var modulePlanMaps = []typedbin.MapDecoder{
	typedbin.Map[string, ModResourceSpec],
	typedbin.Map[ValueType, ValueSchema],
	typedbin.Map[string, ValueType],
	typedbin.Map[string, SlotSpec],
	typedbin.Map[string, rawSlotValue],
}

func ReadModulePlan(source fs.FS) (*ProjectPlan, error) {
	blob, err := openProjectBlob(source, ModulePlanFile)
	if err != nil {
		return nil, errutil.Wrap("load module plan: ", err)
	}
	defer blob.Close()
	data, err := blob.Bytes()
	if err != nil {
		return nil, errutil.Wrap("load module plan: ", err)
	}
	plan, err := typedbin.UnmarshalResource[ProjectPlan](data, modulePlanMaps...)
	if err != nil {
		return nil, errutil.Wrap(ModulePlanFile+": ", err)
	}
	if uint64(plan.Entry) >= uint64(len(plan.Scenes)) || plan.Scenes[plan.Entry].ID != plan.Spec.Entry {
		return nil, errors.New(ModulePlanFile + ": invalid entry index")
	}
	return &plan, nil
}

// OpenModuleProject uses the mounted package source in published applications.
// Authoring builds without a package mount read the current project directory.
func OpenModuleProject() (*ProjectPlan, fs.FS, error) {
	if source, root, ok := resource.Default(); ok {
		if root != "." {
			var err error
			source, err = resource.Sub(source, root)
			if err != nil {
				return nil, nil, err
			}
		}
		plan, err := ReadModulePlan(source)
		return plan, source, err
	}
	return openModuleAuthoringProject()
}
