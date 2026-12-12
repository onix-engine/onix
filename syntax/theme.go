// Package syntax incrementally tokenizes TextMate grammars and colors their
// scopes with VS Code themes. Documents retain line states and token buffers.
package syntax

import (
	"encoding/hex"
	"github.com/onix-engine/onix/internal/errutil"
	"io/fs"
	"strconv"
	"strings"
)

type Color struct{ R, G, B, A uint8 }

func (c Color) Hex() string {
	var out [9]byte
	out[0] = '#'
	hex.Encode(out[1:], []byte{c.R, c.G, c.B, c.A})
	if c.A == 255 {
		return string(out[:7])
	}
	return string(out[:])
}

type FontStyle uint8

const (
	Italic FontStyle = 1 << iota
	Bold
	Underline
	Strikethrough
)

type Style struct {
	Foreground Color
	FontStyle  FontStyle
}

func (s Style) CSS() string {
	var result strings.Builder
	result.WriteString("color:" + s.Foreground.Hex())
	if s.FontStyle&Italic != 0 {
		result.WriteString(";font-style:italic")
	}
	if s.FontStyle&Bold != 0 {
		result.WriteString(";font-weight:bold")
	}
	if s.FontStyle&(Underline|Strikethrough) != 0 {
		result.WriteString(";text-decoration:")
		if s.FontStyle&Underline != 0 {
			result.WriteString("underline ")
		}
		if s.FontStyle&Strikethrough != 0 {
			result.WriteString("line-through")
		}
	}
	return result.String()
}

// ThemeColors contains the UI colors supplied by a theme. A nil field omits
// that color. A pointer to Color{} sets transparent black.
type ThemeColors struct {
	EditorBackground                *Color
	EditorForeground                *Color
	EditorGutterBackground          *Color
	EditorLineNumberForeground      *Color
	EditorCursorForeground          *Color
	EditorSelectionBackground       *Color
	Foreground                      *Color
	DescriptionForeground           *Color
	IconForeground                  *Color
	FocusBorder                     *Color
	WindowActiveBorder              *Color
	WidgetBorder                    *Color
	WidgetShadow                    *Color
	ErrorForeground                 *Color
	InputValidationErrorBackground  *Color
	ButtonBackground                *Color
	ButtonForeground                *Color
	ButtonBorder                    *Color
	ButtonHoverBackground           *Color
	ButtonSecondaryBackground       *Color
	ButtonSecondaryForeground       *Color
	ButtonSecondaryHoverBackground  *Color
	DropdownBackground              *Color
	DropdownForeground              *Color
	DropdownBorder                  *Color
	InputBackground                 *Color
	InputForeground                 *Color
	InputBorder                     *Color
	TitleBarActiveBackground        *Color
	TitleBarActiveForeground        *Color
	SideBarBackground               *Color
	SideBarForeground               *Color
	SideBarSectionHeaderBackground  *Color
	SideBarSectionHeaderForeground  *Color
	ListActiveSelectionBackground   *Color
	ListActiveSelectionForeground   *Color
	ListInactiveSelectionBackground *Color
	ListHoverBackground             *Color
	ListHoverForeground             *Color
	EditorGroupHeaderTabsBackground *Color
	EditorGroupBorder               *Color
	EditorRulerForeground           *Color
	TabActiveBackground             *Color
	TabActiveForeground             *Color
	TabActiveBorder                 *Color
	TabBorder                       *Color
	TabInactiveBackground           *Color
	TabInactiveForeground           *Color
	TabHoverBackground              *Color
	TabHoverForeground              *Color
	StatusBarBackground             *Color
	StatusBarForeground             *Color
	EditorWidgetBackground          *Color
	EditorWidgetForeground          *Color
	EditorWidgetBorder              *Color
	QuickInputBackground            *Color
	QuickInputForeground            *Color
	QuickInputListFocusBackground   *Color
	QuickInputListFocusForeground   *Color
	ScrollbarSliderBackground       *Color
	ToolbarHoverBackground          *Color
	SettingsHeaderForeground        *Color
	SettingsHeaderBorder            *Color
	SettingsDropdownBackground      *Color
	SettingsDropdownForeground      *Color
	SettingsDropdownBorder          *Color
	TextLinkForeground              *Color
	Custom                          []NamedColor
}

// NamedColor defines an additional UI color under an application-specific name.
type NamedColor struct {
	Name  string
	Color Color
}

// ThemeRule selects a leaf scope with optional parent and excluded scopes.
// Nil style properties inherit. An explicit zero FontStyle clears inherited flags.
type ThemeRule struct {
	Foreground *Color
	FontStyle  *FontStyle
	Scope      string
	Parents    []string
	Exclude    []string
}

// Theme can be shared by documents. Treat its fields and rules as read-only
// after passing it to a painter.
type Theme struct {
	Colors         ThemeColors
	BaseForeground *Color
	Name           string
	Type           string
	Rules          []ThemeRule
	BaseFontStyle  FontStyle
}

// CustomColor looks up an application-specific UI color. Later entries win.
func (c *ThemeColors) CustomColor(name string) (Color, bool) {
	for i := len(c.Custom) - 1; i >= 0; i-- {
		if entry := c.Custom[i]; entry.Name == name {
			return entry.Color, true
		}
	}
	return Color{}, false
}

func (t *Theme) EditorBackground() Color {
	if t.Colors.EditorBackground != nil {
		return *t.Colors.EditorBackground
	}
	if t.Type == "light" {
		return Color{255, 255, 255, 255}
	}
	return Color{30, 30, 30, 255}
}

func (t *Theme) EditorGutterBackground() Color {
	if t.Colors.EditorGutterBackground != nil {
		return *t.Colors.EditorGutterBackground
	}
	return t.EditorBackground()
}

func (t *Theme) EditorForeground() Color {
	if t.Colors.EditorForeground != nil {
		return *t.Colors.EditorForeground
	}
	if t.BaseForeground != nil {
		return *t.BaseForeground
	}
	if t.Type == "light" {
		return Color{0, 0, 0, 255}
	}
	return Color{212, 212, 212, 255}
}

func scopeMatches(selector, scope string) bool {
	return selector == "*" || scope == selector || strings.HasPrefix(scope, selector) && len(scope) > len(selector) && scope[len(selector)] == '.'
}

func (s *ThemeRule) score(stack []string) uint64 {
	for _, excluded := range s.Exclude {
		for _, scope := range stack {
			if scopeMatches(excluded, scope) {
				return 0
			}
		}
	}
	for i := len(stack) - 1; i >= 0; i-- {
		if !scopeMatches(s.Scope, stack[i]) {
			continue
		}
		parent := len(s.Parents) - 1
		parentSpecificity := 0
		for j := i - 1; j >= 0 && parent >= 0; j-- {
			if scopeMatches(s.Parents[parent], stack[j]) {
				parentSpecificity += len(s.Parents[parent])
				parent--
			}
		}
		if parent < 0 {
			return uint64(i+1)<<48 | uint64(len(s.Scope))<<32 | uint64(len(s.Parents)+1)<<24 | uint64(parentSpecificity)
		}
	}
	return 0
}

// Resolve applies scope specificity, property inheritance and last-rule wins.
func (t *Theme) Resolve(scopes ...string) Style {
	style := Style{FontStyle: t.BaseFontStyle}
	if t.BaseForeground != nil {
		style.Foreground = *t.BaseForeground
	} else {
		style.Foreground = t.EditorForeground()
	}
	var colorScore, fontScore uint64
	for i := range t.Rules {
		rule := &t.Rules[i]
		score := rule.score(scopes)
		if score == 0 {
			continue
		}
		if rule.Foreground != nil && score >= colorScore {
			style.Foreground, colorScore = *rule.Foreground, score
		}
		if rule.FontStyle != nil && score >= fontScore {
			style.FontStyle, fontScore = *rule.FontStyle, score
		}
	}
	return style
}

var BuiltinThemeIDs = [...]string{"monokai", "dark-plus", "light-plus"}

func BuiltinTheme(id string) (*Theme, error) {
	switch id {
	case "monokai":
		return &builtinThemes.Monokai, nil
	case "dark-plus":
		return &builtinThemes.DarkPlus, nil
	case "light-plus":
		return &builtinThemes.LightPlus, nil
	}
	return nil, errutil.Wrap("unknown built-in theme "+strconv.Quote(id)+": ", fs.ErrNotExist)
}
