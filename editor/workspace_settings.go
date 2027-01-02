package editor

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/onix-engine/onix"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/resource"
	"github.com/onix-engine/onix/window"
)

func (a *ModuleEditor) layoutWorkspaceSettings[C ~uint8](dialog, title, save string, categories []settingsCategoryItem, category C) settingsDialogLayout[C] {
	b := &a.dialogUI.htmlDialogFrames[dialog].styles
	layout := newSettingsDialogLayout[C](a.layout().Root, save)
	p := layout.panel
	a.dialogLabel(dialog, b.join(dialog, "-title"), title, 24, 22, p.W-70, 28)
	a.dialogElementStyle(dialog, b.join(dialog, "-sidebar"), 1, 64, layout.sidebar.W, p.H-65, ";background:#20232b")
	a.dialogElementStyle(dialog, b.join(dialog, "-header-divider"), 1, 64, p.W-2, 1, ";background:#3b404b")
	a.dialogElementStyle(dialog, b.join(dialog, "-sidebar-divider"), layout.sidebar.W+1, 64, 1, p.H-65, ";background:#3b404b")
	for index, item := range categories {
		r := layout.categoryRect(C(index))
		active := category == C(index)
		a.dialogButton(dialog, b.join(dialog, "-category-", item.Key), item.Label, r.X-p.X, r.Y-p.Y, r.W, r.H, active)
		if active {
			a.dialogLabel(dialog, b.join(dialog, "-category-title"), item.Label, layout.content.X-p.X, layout.content.Y-p.Y+14, layout.content.W, 26)
		}
	}
	r := layout.action
	a.dialogButton(dialog, b.join(dialog, "-save"), save, r.X-p.X, r.Y-p.Y, r.W, r.H, false)
	a.dialogClose(dialog)
	return layout
}

func (a *ModuleEditor) layoutWorkspacePreferences() {
	const dialog = "preferences"
	b := &a.dialogUI.htmlDialogFrames[dialog].styles
	layout := a.layoutWorkspaceSettings(dialog, "Preferences", "Save Preferences", preferencesCategories[:], a.preferencesCategory)
	field := func(index int, name, label, kind, value string) {
		r := layout.fieldRect(index)
		x, y := r.X-layout.panel.X, r.Y-layout.panel.Y
		labelX := layout.content.X - layout.panel.X
		a.dialogLabel(dialog, b.join("preferences-label-", name), label, labelX, y+5, x-labelX-16, 24)
		a.dialogField(dialog, name, kind, value, x, y, r.W, r.H)
	}
	switch a.preferencesCategory {
	case preferencesEditing:
		field(0, "preferences.snapToGrid", "Snap to Grid", "bool", strconv.FormatBool(a.preferencesDraft.SnapToGrid))
	case preferencesOpenAI:
		config := a.preferencesDraft.OpenAI
		field(0, preferencesOpenAIBaseURLField, "Base URL", "string", config.BaseURL)
		field(1, preferencesOpenAIAPIKeyField, "API Key", "string", config.APIKey)
		field(2, preferencesOpenAIModelField, "Model", "string", config.Model)
	}
}

func (a *ModuleEditor) saveWorkspacePreferences() error {
	next := a.preferencesDraft
	next.OpenAI.BaseURL = strings.TrimSpace(next.OpenAI.BaseURL)
	next.OpenAI.APIKey = strings.TrimSpace(next.OpenAI.APIKey)
	next.OpenAI.Model = strings.TrimSpace(next.OpenAI.Model)
	if next.OpenAI.BaseURL != "" {
		baseURL, err := url.Parse(next.OpenAI.BaseURL)
		if err != nil || (baseURL.Scheme != "http" && baseURL.Scheme != "https") || baseURL.Hostname() == "" || baseURL.User != nil {
			a.preferencesCategory = preferencesOpenAI
			return fmt.Errorf("Enter a valid HTTP or HTTPS Base URL without credentials")
		}
	}
	if err := saveEditorSettings(next); err != nil {
		return err
	}
	a.settings = next
	a.status = "Preferences saved"
	a.closeWorkspaceDialog()
	return nil
}

// Bind the authored controls once. Checkbox values come from the draft so a
// dependency change is reflected even when the user edited that box earlier.
type settingsCheckbox struct {
	name, inputID, labelID string
}

func newSettingsCheckbox(name string) settingsCheckbox {
	return settingsCheckbox{name: name, inputID: htmlDialogFieldID("project", name), labelID: "project-label-" + name}
}

var (
	featureCheckboxes [len(projectRuntimeFeatureDescriptors)]settingsCheckbox
	decoderCheckboxes [len(projectImageDecoderDescriptors)]settingsCheckbox
	resourceIDs       = [...]project.ResourceID{
		project.ResourceFont, project.ResourceAudio, project.ResourceVideo, project.ResourceHTML,
	}
	resourceCheckboxes  [len(resourceIDs)]settingsCheckbox
	compressionCheckbox = newSettingsCheckbox("project.engine.textureCompression")
	textureExcludesID   = htmlDialogFieldID("project", textureExcludesField)
)

func init() {
	for i, feature := range projectRuntimeFeatureDescriptors {
		featureCheckboxes[i] = newSettingsCheckbox("project.engine.features." + string(feature.ID))
	}
	for i, decoder := range projectImageDecoderDescriptors {
		decoderCheckboxes[i] = newSettingsCheckbox("project.engine.imageDecoders." + string(decoder.ID))
	}
	for i, resource := range resourceIDs {
		resourceCheckboxes[i] = newSettingsCheckbox("project.engine.resources." + string(resource))
	}
}

const (
	textureExcludesField   = "project.engine.textureCompressionExcludes"
	projectClearColorField = "project.clearColor"
	packageSelectID        = "project-input-resource-packages.package"
)

var (
	launchEnabled     = newSettingsCheckbox("project.launch.enabled")
	windowBorder      = newSettingsCheckbox("project.window.border")
	windowShadow      = newSettingsCheckbox("project.window.shadow")
	windowTransparent = newSettingsCheckbox("project.window.transparent")
	windowResizable   = newSettingsCheckbox("project.window.resizable")
	windowTaskbar     = newSettingsCheckbox("project.window.showInTaskbar")
	windowTopmost     = newSettingsCheckbox("project.window.alwaysOnTop")
	windowVsync       = newSettingsCheckbox("project.window.vsync")
	windowAntialias   = newSettingsCheckbox("project.window.antialias")
	packageRequired   = newSettingsCheckbox(resourcePackagesRequiredField)
	windowDecorations = windowDecorationOptions()
	viewportModes     = viewportModeOptions()
	clearColorID      = htmlDialogFieldID("project", projectClearColorField)
	packageNameID     = htmlDialogFieldID("project", resourcePackagesNameField)
)

func (a *ModuleEditor) layoutWorkspaceProjectSettings() {
	layout := a.layoutWorkspaceSettings("project", "Project Settings", "Save Project", projectSettingsCategories[:], a.projectCategory)
	switch a.projectCategory {
	case projectSettingsWindow:
		a.layoutSettingsPage(layout, "project-window")
		a.layoutWindowSettings(&a.Document.Spec)
	case projectSettingsLaunch:
		a.layoutSettingsPage(layout, "project-launch")
		a.layoutLaunchSettings(&a.Document.Spec)
	case projectSettingsRendering:
		a.layoutSettingsPage(layout, "project-rendering")
		a.layoutRenderingSettings(&a.Document.Spec)
	case projectSettingsFeatures:
		a.layoutSettingsPage(layout, "project-features")
		for i, descriptor := range projectRuntimeFeatureDescriptors {
			a.settingsCheckbox(featureCheckboxes[i], a.projectEngine.HasFeature(descriptor.ID))
		}
	case projectSettingsResources:
		a.layoutSettingsPage(layout, "project-resources")
		for i, resource := range resourceIDs {
			a.settingsCheckbox(resourceCheckboxes[i], a.projectEngine.HasResource(resource))
		}
		for i, descriptor := range projectImageDecoderDescriptors {
			a.settingsCheckbox(decoderCheckboxes[i], projectImageDecoderEnabled(a.projectEngine.ImageDecoders, descriptor.ID))
		}
		a.settingsCheckbox(compressionCheckbox, a.projectEngine.TextureCompression)
		a.projectListField(textureExcludesField, a.projectEngine.TextureCompressionExcludes)

	case projectSettingsResourcePackages:
		a.layoutSettingsPage(layout, "project-packages")
		a.layoutWorkspacePackages()
	}
}

func (a *ModuleEditor) layoutSettingsPage(layout settingsDialogLayout[projectSettingsCategory], id string) {
	p, c := layout.panel, layout.content
	panel := a.dialogElement("project", id, c.X-p.X, c.Y-p.Y+42, c.W, c.H-42)
	panel.Class = "settings-page"
	switch {
	case c.W < 360:
		panel.Class = "settings-page narrow"
	case c.W < 540:
		panel.Class = "settings-page compact"
	}
}

func (a *ModuleEditor) settingsCheckbox(field settingsCheckbox, checked bool) {
	frame := a.dialogUI.htmlDialogFrames["project"]
	input := frame.element(field.inputID)
	if value, ok := a.dialogValues[field.inputID]; ok {
		checked = value == "true"
	}
	input.LabelRef = field.labelID
	label := frame.element(field.labelID)
	label.Hidden, label.Style = false, "display:block"
	input.Hidden, input.Style = false, "display:inline-block"
	input.Checked, input.CheckedSet = checked, true
	a.dialogFields[field.inputID] = workspaceDialogField{Name: field.name, Kind: "bool", Value: strconv.FormatBool(checked)}
}

func settingValue[T bool | int](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func (a *ModuleEditor) layoutWindowSettings(spec *project.ProjectSpec) {
	b := &a.dialogUI.htmlDialogFrames["project"].styles
	w := &spec.Window
	a.projectField("project.window.title", "string", w.Title)
	a.projectField(projectWindowIconField, "string", w.Icon)
	a.projectButton(b.join(b.dialogID("project", projectWindowIconField), "-browse"), "").Class = "dialog-path-browse"
	a.projectDimensions("project.window.", w.Width, w.Height, spec.Viewport.Width, spec.Viewport.Height)
	a.projectField("project.window.fps", "number", b.indexed("", settingValue(w.FPS, onix.DefaultTargetFPS)))
	a.projectField("project.window.tps", "number", b.indexed("", settingValue(w.TPS, onix.DefaultTargetTPS)))
	a.projectSelect("project.window.decorations", cmp.Or(string(w.Decorations), string(window.DecorationSystem)), windowDecorations)
	a.projectField("project.window.titleBarHeight", "number", b.decimal(w.TitleBarHeight, 64))
	a.projectField("project.window.cornerRadius", "number", b.indexed("", cmp.Or(w.CornerRadius, window.DefaultCornerRadius)))
	a.settingsCheckbox(windowBorder, settingValue(w.Border, true))
	a.settingsCheckbox(windowShadow, settingValue(w.Shadow, true))
	a.settingsCheckbox(windowTransparent, w.Transparent)
	a.settingsCheckbox(windowResizable, settingValue(w.Resizable, true))
	a.settingsCheckbox(windowTaskbar, settingValue(w.ShowInTaskbar, true))
	a.settingsCheckbox(windowTopmost, settingValue(w.AlwaysOnTop, false))
	a.projectField("project.window.drmDevice", "string", w.DRMDevice)
	a.projectField("project.window.drmConnectorId", "number", b.retain(strconv.AppendUint(b.scratch, uint64(w.DRMConnectorID), 10)))
}

func (a *ModuleEditor) layoutLaunchSettings(spec *project.ProjectSpec) {
	b := &a.dialogUI.htmlDialogFrames["project"].styles
	var c project.LaunchConfig
	if spec.Launch != nil {
		c = *spec.Launch
	}
	a.settingsCheckbox(launchEnabled, settingValue(c.Enabled, true))
	a.projectField("project.launch.background", "string", c.Background)
	a.projectField(launchLogoField, "string", c.Logo)
	a.projectField(launchImageField, "string", c.BackgroundImage)
	for _, name := range [...]string{launchLogoField, launchImageField} {
		a.projectButton(b.join(b.dialogID("project", name), "-browse"), "").Class = "dialog-path-browse"
	}
	a.projectField("project.launch.logoScale", "number", b.decimal(float64(cmp.Or(c.LogoScale, .24)), 32))
	a.projectSelect("project.launch.fit", cmp.Or(c.Fit, "cover"), []string{"cover", "contain", "stretch"})
	a.projectSelect("project.launch.progress.style", cmp.Or(c.Progress.Style, "spinner"), []string{"spinner", "bar", "none"})
	resolved, _ := spec.LaunchSettings()
	a.projectField("project.launch.progress.delay", "number", b.indexed("", resolved.IndicatorDelay()))
	a.projectField("project.launch.progress.color", "string", c.Progress.Color)
	a.projectField("project.launch.progress.trackColor", "string", c.Progress.TrackColor)
}

func (a *ModuleEditor) layoutRenderingSettings(spec *project.ProjectSpec) {
	b := &a.dialogUI.htmlDialogFrames["project"].styles
	v, w := &spec.Viewport, &spec.Window
	a.projectDimensions("project.viewport.", v.Width, v.Height, w.Width, w.Height)
	a.projectButton("project-match-window", "Use Window Size")
	a.projectSelect("project.viewport.mode", cmp.Or(string(v.Mode), string(window.ViewportModeContain)), viewportModes)
	color := a.projectField(projectClearColorField, "string", spec.ClearColor)
	swatch := a.projectButton("project-color-picker", "")
	if rgba, err := workspacePickerRGBA(color); err == nil && color != "" {
		swatch.Style = b.background(swatch.Style, rgba[:])
	}
	defaults := window.DefaultOptions()
	a.projectField("project.window.renderScale", "number", b.decimal(cmp.Or(w.RenderScale, defaults.RenderScale), 64))
	a.projectField("project.window.maxDevicePixelRatio", "number", b.decimal(cmp.Or(w.MaxDevicePixelRatio, defaults.MaxDevicePixelRatio), 64))
	a.settingsCheckbox(windowVsync, settingValue(w.Vsync, true))
	a.settingsCheckbox(windowAntialias, settingValue(w.Antialias, defaults.Antialias))
}

func (a *ModuleEditor) projectDimensions(prefix string, width, height, fallbackWidth, fallbackHeight int) {
	b := &a.dialogUI.htmlDialogFrames["project"].styles
	if width == 0 || height == 0 {
		other := "project.window."
		if prefix == other {
			other = "project.viewport."
		}
		w := cmp.Or(a.dialogValues[b.dialogID("project", b.join(other, "width"))], b.indexed("", fallbackWidth))
		h := cmp.Or(a.dialogValues[b.dialogID("project", b.join(other, "height"))], b.indexed("", fallbackHeight))
		a.projectField(b.join(prefix, "width"), "number", w)
		a.projectField(b.join(prefix, "height"), "number", h)
		return
	}
	a.projectField(b.join(prefix, "width"), "number", b.indexed("", width))
	a.projectField(b.join(prefix, "height"), "number", b.indexed("", height))
}

func (a *ModuleEditor) matchViewportToWindow() {
	for _, dimension := range [...]string{"width", "height"} {
		source := htmlDialogFieldID("project", "project.window."+dimension)
		target := htmlDialogFieldID("project", "project.viewport."+dimension)
		value, edited := a.dialogValues[source]
		if !edited {
			value = a.dialogFields[source].Value
		}
		a.dialogValues[target] = value
	}
	a.changed()
}

func (a *ModuleEditor) projectField(name, kind, value string) string {
	frame := a.dialogUI.htmlDialogFrames["project"]
	id := frame.styles.dialogID("project", name)
	if draft, ok := a.dialogValues[id]; ok {
		value = draft
	}
	a.dialogFields[id] = workspaceDialogField{Name: name, Kind: kind, Value: value}
	input := frame.element(id)
	input.Hidden, input.Style = false, "display:block"
	if kind == "textarea" {
		input.Text, input.TextSet = value, true
	} else {
		input.Value, input.ValueSet = value, true
	}
	return value
}

func (a *ModuleEditor) projectListField(name string, values []string) {
	b := &a.dialogUI.htmlDialogFrames["project"].styles
	buf := b.scratch
	for i, value := range values {
		if i != 0 {
			buf = append(buf, '\n')
		}
		buf = append(buf, value...)
	}
	a.projectField(name, "textarea", b.retain(buf))
}

func (a *ModuleEditor) projectSelect(name, value string, options []string) *editorDialogElement {
	frame := a.dialogUI.htmlDialogFrames["project"]
	id := frame.styles.join("project-input-", name)
	if draft, ok := a.dialogValues[id]; ok {
		value = draft
	}
	a.dialogFields[id] = workspaceDialogField{Name: name, Kind: "string", Value: value}
	frame.selectElement(id, options, value)
	input := frame.element(id)
	input.Hidden, input.Style = false, "display:block"
	return input
}

func (a *ModuleEditor) projectButton(id, label string) *editorDialogElement {
	button := a.dialogButton("project", id, label, 0, 0, 0, 0, false)
	button.Style = "display:flex"
	return button
}

func (a *ModuleEditor) layoutWorkspacePackages() {
	rules := a.packages.Packages
	frame := a.dialogUI.htmlDialogFrames["project"]
	options := frame.names[:0]
	selected := a.packageIndex >= 0 && a.packageIndex < len(rules)
	value := "No packages"
	if selected {
		for i := range rules {
			options = append(options, rules[i].Name)
		}
		value = options[a.packageIndex]
	} else {
		options = append(options, value)
	}
	frame.names = options
	selector := a.projectSelect("resource-packages.package", value, options)
	selector.Disabled, selector.DisabledSet = !selected, true
	a.projectButton("project-resource-packages-add", "Add Package")
	remove := a.projectButton("project-resource-packages-remove", "Remove")
	remove.Disabled, remove.Class = !selected, "danger"
	a.projectListField(resourcePackagesKeepField, a.packages.Keep)
	if !selected {
		return
	}
	container := a.dialogUI.htmlDialogFrames["project"].element("project-package-rules")
	container.Hidden, container.Style = false, "display:block"
	rule := &rules[a.packageIndex]
	a.projectField(resourcePackagesNameField, "string", rule.Name)
	a.projectField(resourcePackagesURLField, "string", rule.URL)
	a.settingsCheckbox(packageRequired, rule.Required)
	a.projectListField(resourcePackagesIncludeField, rule.Include)
	a.projectListField(resourcePackagesExcludeField, rule.Exclude)
	a.projectListField(resourcePackagesDependenciesField, rule.Dependencies)
}

func (a *ModuleEditor) commitPackageName() error {
	name, edited := a.dialogValues[packageNameID]
	if !edited || a.packageIndex < 0 || a.packageIndex >= len(a.packages.Packages) {
		return nil
	}
	name = strings.TrimSpace(name)
	rules := a.packages.Packages
	old := rules[a.packageIndex].Name
	if name == old {
		return nil
	}
	if !resource.ValidPackageName(name) || name == resource.BasePackage {
		return fmt.Errorf("invalid or reserved package name %q", name)
	}
	for _, rule := range rules {
		if rule.Name == name {
			return fmt.Errorf("package %q already exists", name)
		}
	}
	rules[a.packageIndex].Name = name
	for _, rule := range rules {
		for i, dependency := range rule.Dependencies {
			if dependency == old {
				rule.Dependencies[i] = name
			}
		}
	}
	return nil
}

func (a *ModuleEditor) addWorkspacePackage() error {
	if err := a.commitPackageName(); err != nil {
		return err
	}
	used := make(map[string]bool, len(a.packages.Packages))
	for _, rule := range a.packages.Packages {
		used[rule.Name] = true
	}
	index := 1
	for used["package"+strconv.Itoa(index)] {
		index++
	}
	rule := resourcePackageRule{Name: "package" + strconv.Itoa(index)}
	a.packageIndex = len(a.packages.Packages)
	a.packages.Packages = append(a.packages.Packages, rule)
	a.packageDirty = true
	a.clearPackageDialogValues()
	return nil
}

func (a *ModuleEditor) removeWorkspacePackage() error {
	rules := a.packages.Packages
	if a.packageIndex < 0 || a.packageIndex >= len(rules) {
		return nil
	}
	name := rules[a.packageIndex].Name
	for i, rule := range rules {
		if i != a.packageIndex && slices.Contains(rule.Dependencies, name) {
			return fmt.Errorf("package %q is required by %q", name, rule.Name)
		}
	}
	a.packages.Packages = slices.Delete(rules, a.packageIndex, a.packageIndex+1)
	a.packageIndex = min(a.packageIndex, len(a.packages.Packages)-1)
	a.packageDirty = true
	a.clearPackageDialogValues()
	return nil
}

func (a *ModuleEditor) setWorkspacePackageValue(name, value string) {
	if name != "resource-packages.package" {
		a.packageDirty = true
	}
	patterns := func(value string) []string {
		values := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' })
		result := values[:0]
		for _, pattern := range values {
			if pattern = strings.TrimSpace(pattern); pattern != "" {
				result = append(result, pattern)
			}
		}
		return result
	}
	if name == "resource-packages.package" {
		delete(a.dialogValues, packageSelectID)
		for i, rule := range a.packages.Packages {
			if rule.Name == value {
				if err := a.commitPackageName(); err != nil {
					a.report(err)
					return
				}
				a.packageIndex = i
				a.clearPackageDialogValues()
				a.changed()
				return
			}
		}
		return
	}
	if name == resourcePackagesKeepField {
		a.packages.Keep = patterns(value)
		return
	}
	if a.packageIndex < 0 || a.packageIndex >= len(a.packages.Packages) {
		return
	}
	rule := &a.packages.Packages[a.packageIndex]
	switch name {
	case resourcePackagesNameField:
		// The current name stays stable until the edit is committed.
		return
	case resourcePackagesURLField:
		rule.URL = strings.TrimSpace(value)
	case resourcePackagesIncludeField:
		rule.Include = patterns(value)
	case resourcePackagesExcludeField:
		rule.Exclude = patterns(value)
	case resourcePackagesDependenciesField:
		rule.Dependencies = patterns(value)
	case resourcePackagesRequiredField:
		rule.Required = value == "true"
	}
}

func (a *ModuleEditor) layoutWorkspaceBuild(p rect) {
	const dialog = "build"
	b := &a.dialogUI.htmlDialogFrames[dialog].styles
	resourcesOnly := a.buildOptions.ResourcesOnly
	a.dialogLabel(dialog, "build-title", "Build Project", 24, 22, p.W-378, 28)
	a.dialogButton(dialog, "build-full-project", "Full Project", p.W-344, 18, 132, 32, !resourcesOnly)
	a.dialogButton(dialog, "build-resources-only", "Resources Only", p.W-208, 18, 148, 32, resourcesOnly)
	a.dialogLabel(dialog, "build-platform-label", "Platform", 24, 70, p.W-48, 24)
	platforms := buildPlatforms()
	const columns = 4
	w := (p.W - 48) / columns
	for i, platform := range platforms {
		e := a.dialogButton(dialog, b.join("build-platform-", string(platform)), buildPlatformLabel(platform), 24+float32(i%columns)*w, 100+float32(i/columns)*36, w, 32, a.buildOptions.Platform == platform)
		e.IconSource = b.join("onix-titlebar/", string(buildPlatformIcon(platform)), ".svg")
	}
	y := 146 + float32((len(platforms)-1)/columns)*36
	a.dialogLabel(dialog, "build-mode-label", "Configuration", 24, y, p.W-48, 24)
	for i, mode := range []BuildMode{BuildModeDebug, BuildModeRelease} {
		a.dialogButton(dialog, b.join("build-mode-", string(mode)), buildModeLabel(mode), 24+float32(i)*(p.W-48)/2, y+30, (p.W-48)/2, 32, a.buildOptions.Mode == mode)
	}
	y += 82
	backends := render.Backends(string(a.buildOptions.Platform))
	backend, _ := render.ResolveBackend(string(a.buildOptions.Platform), a.buildOptions.Backend)
	a.dialogLabel(dialog, "build-backend-label", "Renderer", 24, y-6, p.W-48, 24)
	for i, value := range backends {
		w := (p.W - 48) / float32(len(backends))
		label := value.String()
		if a.buildOptions.Platform == BuildPlatformHarmonyOS {
			switch value {
			case render.BackendVulkan:
				label = "Vulkan · Native ARM64"
			case render.BackendWebGL:
				label = "WebGL 2 · ArkWeb"
			}
		}
		if i == 0 {
			label = b.join(label, " (default)")
		}
		a.dialogButton(dialog, b.join("build-backend-", string(value)), label, 24+float32(i)*w, y+24, w, 30, backend == value)
	}
	submit := "Build Resources"
	if resourcesOnly {
		a.dialogLabel(dialog, "build-resources-info", "Export catalog.bin and .dat files without rebuilding the application.", 24, y+72, p.W-48, 24)
	} else {
		submit = a.layoutWorkspaceAppOptions(p, y+72, backend)
	}
	a.dialogLabel(dialog, "build-output-label", "Output", 24, p.H-88, p.W-48, 20)
	output := a.dialogElement(dialog, "build-output", 24, p.H-64, p.W-230, 40)
	if key := a.buildOptions.outputKey(); !output.TextSet || a.buildOutput != key {
		a.buildOutput = key
		output.Text, output.TextSet = key.path(), true
	}
	a.dialogButton(dialog, "build-submit", submit, p.W-190, p.H-54, 166, 32, false)
	a.dialogClose(dialog)
}

func (a *ModuleEditor) layoutWorkspaceAppOptions(p rect, y float32, backend render.Backend) string {
	const dialog = "build"
	b := &a.dialogUI.htmlDialogFrames[dialog].styles
	architectures := buildArchitectures(a.buildOptions.Platform)
	if len(architectures) != 0 {
		a.dialogLabel(dialog, "build-architecture-label", "Architecture", 24, y-6, p.W-48, 24)
		w := (p.W - 48) / float32(len(architectures))
		for i, value := range architectures {
			a.dialogButton(dialog, b.join("build-architecture-", string(value)), buildArchitectureLabel(value), 24+float32(i)*w, y+24, w, 30, a.buildOptions.Architecture == value)
		}
		y += 72
	}
	formats := buildPackageFormats(a.buildOptions.Platform)
	if len(formats) != 0 {
		a.dialogLabel(dialog, "build-package-format-label", "Package", 24, y-6, p.W-48, 24)
		w := (p.W - 48) / float32(len(formats))
		for i, value := range formats {
			a.dialogButton(dialog, b.join("build-package-format-", string(value)), buildPackageFormatLabel(value), 24+float32(i)*w, y+24, w, 30, a.buildOptions.PackageFormat == value)
		}
		y += 72
	}
	i := 0
	field := func(name, label, kind, value string) {
		w := (p.W - 60) / 2
		x := 24 + float32(i%2)*(w+12)
		rowY := y + float32(i/2)*62
		i++
		a.dialogLabel(dialog, b.join("build-label-", name), label, x, rowY, w, 22)
		if _, ok := dialogPathPickers[name]; ok {
			a.dialogPathField(dialog, name, kind, value, x, rowY+24, w, 30)
		} else {
			a.dialogField(dialog, name, kind, value, x, rowY+24, w, 30)
		}
	}
	field(buildAppNameField, "App Name", "string", a.buildOptions.AppName)
	submit := "Build Project"
	switch a.buildOptions.Platform {
	case BuildPlatformAndroid:
		field(buildJavaPackageField, "Java Package", "string", a.buildOptions.JavaPackage)
		field(buildAndroidMinSDKField, "Minimum SDK", "number", b.indexed("", a.buildOptions.AndroidMinSDK))
		field(buildAndroidSDKField, "Android SDK", "string", a.buildOptions.AndroidSDK)
		field(buildAndroidNDKField, "Android NDK", "string", a.buildOptions.AndroidNDK)
	case BuildPlatformHarmonyOS:
		submit = "Build HAP"
		if a.buildOptions.PackageFormat == BuildPackageProject {
			submit = "Export Project"
		}
		field(buildHarmonyBundleField, "Bundle Name", "string", a.buildOptions.HarmonyBundleName)
		if backend == render.BackendVulkan || a.buildOptions.PackageFormat != BuildPackageProject {
			field(buildHarmonyToolsField, "HarmonyOS Command Line Tools", "string", a.buildOptions.HarmonyTools)
		}
		if backend == render.BackendVulkan {
			field(buildHarmonyGoField, "OpenHarmony Go Root", "string", a.buildOptions.HarmonyGoRoot)
		}
	case BuildPlatformWeb:
		field(buildWebTitleField, "Page Title", "string", a.buildOptions.WebTitle)
	case BuildPlatformWeChat:
		field(buildWeChatAppIDField, "App ID", "string", a.buildOptions.WeChatAppID)
	}
	return submit
}

func (a *ModuleEditor) handleWorkspaceBuildAction(id string) {
	switch {
	case id == "build-full-project", id == "build-resources-only":
		a.buildOptions.ResourcesOnly = id == "build-resources-only"
		a.changed()
	case strings.HasPrefix(id, "build-platform-"):
		platform := BuildPlatform(strings.TrimPrefix(id, "build-platform-"))
		for _, value := range buildPlatforms() {
			if value == platform {
				a.buildOptions.Platform = platform
				a.buildOptions.Backend = ""
				a.buildOptions.PackageFormat, _ = normalizedBuildPackageFormat(platform, "")
				a.buildOptions.Architecture = defaultBuildArchitecture()
				if platform == BuildPlatformHarmonyOS {
					if a.buildOptions.HarmonyTools == "" {
						a.buildOptions.HarmonyTools = defaultHarmonyToolsDir()
					}
					if a.buildOptions.HarmonyGoRoot == "" {
						a.buildOptions.HarmonyGoRoot = defaultHarmonyGoRoot()
					}
				}
				a.changed()
				break
			}
		}
	case strings.HasPrefix(id, "build-backend-"):
		backend := render.Backend(strings.TrimPrefix(id, "build-backend-"))
		if _, err := render.ResolveBackend(string(a.buildOptions.Platform), backend); err == nil {
			a.buildOptions.Backend = backend
			a.changed()
		}
	case strings.HasPrefix(id, "build-mode-"):
		a.buildOptions.Mode = BuildMode(strings.TrimPrefix(id, "build-mode-"))
		a.changed()
	case strings.HasPrefix(id, "build-architecture-"):
		a.buildOptions.Architecture = BuildArchitecture(strings.TrimPrefix(id, "build-architecture-"))
		a.changed()
	case strings.HasPrefix(id, "build-package-format-"):
		a.buildOptions.PackageFormat = BuildPackageFormat(strings.TrimPrefix(id, "build-package-format-"))
		a.changed()
	case id == "build-submit":
		if !a.buildOptions.ResourcesOnly && a.buildOptions.Platform == BuildPlatformAndroid && a.buildOptions.AndroidMinSDK < 1 {
			a.report(fmt.Errorf("Minimum SDK must be positive"))
			return
		}
		if err := a.startModuleBuild(); err != nil {
			a.buildError = err.Error()
			a.buildOpen = false
			a.showWorkspaceDialog("build-error")
		}
	}
}

func (a *ModuleEditor) setWorkspaceBuildValue(name, value string) {
	switch name {
	case buildAppNameField:
		a.buildOptions.AppName = value
	case buildJavaPackageField:
		a.buildOptions.JavaPackage = value
	case buildAndroidMinSDKField:
		a.buildOptions.AndroidMinSDK, _ = strconv.Atoi(value)
	case buildAndroidSDKField:
		a.buildOptions.AndroidSDK = value
	case buildAndroidNDKField:
		a.buildOptions.AndroidNDK = value
	case buildHarmonyBundleField:
		a.buildOptions.HarmonyBundleName = value
	case buildHarmonyToolsField:
		a.buildOptions.HarmonyTools = value
	case buildHarmonyGoField:
		a.buildOptions.HarmonyGoRoot = value
	case buildWebTitleField:
		a.buildOptions.WebTitle = value
	case buildWeChatAppIDField:
		a.buildOptions.WeChatAppID = value
	}
}

func (a *ModuleEditor) setWorkspaceEngineValue(name, value string) {
	config := a.projectEngine
	switch {
	case strings.HasPrefix(name, "project.engine.features."):
		config, _ = setProjectRuntimeFeature(config, project.RuntimeFeatureID(strings.TrimPrefix(name, "project.engine.features.")), value == "true")
	case strings.HasPrefix(name, "project.engine.resources."):
		config = setProjectResource(config, project.ResourceID(strings.TrimPrefix(name, "project.engine.resources.")), value == "true")
	case strings.HasPrefix(name, "project.engine.imageDecoders."):
		config.ImageDecoders = setProjectImageDecoder(config.ImageDecoders, project.ImageDecoderID(strings.TrimPrefix(name, "project.engine.imageDecoders.")), value == "true")
	case name == "project.engine.textureCompression":
		config.TextureCompression = value == "true"
	case name == textureExcludesField:
		// Keep the unmodified text in the dialog until save so blank lines remain editable.
		a.projectEngineDirty = true
		return
	default:
		return
	}
	a.projectEngine, a.projectEngineDirty = config, true
	a.changed()
}
