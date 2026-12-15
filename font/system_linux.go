//go:build linux && !android && !openharmony && cgo

package font

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>

// Load the public Fontconfig ABI lazily. Minimal Linux installations can
// still use the directory search without Fontconfig or its development files.
typedef struct _FcPattern FcPattern;
typedef struct _FcConfig FcConfig;
typedef struct {
	int nfont;
	int sfont;
	FcPattern **fonts;
} FcFontSet;

static FcPattern *(*parseName)(const unsigned char *);
static int (*substitute)(FcConfig *, FcPattern *, int);
static void (*defaults)(FcPattern *);
static FcPattern *(*matchFont)(FcConfig *, FcPattern *, int *);
static void (*destroyPattern)(FcPattern *);
static int (*getString)(const FcPattern *, const char *, int, unsigned char **);
static FcFontSet *(*getFonts)(FcConfig *, int);
static FcConfig *(*currentConfig)(void);

static int loadFontconfig(void) {
	void *lib = dlopen("libfontconfig.so.1", RTLD_LAZY | RTLD_LOCAL);
	if (!lib) return 0;
	parseName = dlsym(lib, "FcNameParse");
	substitute = dlsym(lib, "FcConfigSubstitute");
	defaults = dlsym(lib, "FcDefaultSubstitute");
	matchFont = dlsym(lib, "FcFontMatch");
	destroyPattern = dlsym(lib, "FcPatternDestroy");
	getString = dlsym(lib, "FcPatternGetString");
	getFonts = dlsym(lib, "FcConfigGetFonts");
	currentConfig = dlsym(lib, "FcConfigGetCurrent");
	if (parseName && substitute && defaults && matchFont && destroyPattern &&
	    getString && getFonts && currentConfig) return 1;
	dlclose(lib);
	return 0;
}

static FcPattern *defaultFontMatch(void) {
	FcPattern *query = parseName((const unsigned char *)"sans-serif");
	if (!query) return NULL;
	FcPattern *match = NULL;
	if (substitute(NULL, query, 0)) { // FcMatchPattern
		defaults(query);
		int result;
		match = matchFont(NULL, query, &result);
	}
	destroyPattern(query);
	return match;
}

static void releaseMatch(FcPattern *match) { destroyPattern(match); }

static const char *fontProperty(FcPattern *pattern, const char *name) {
	unsigned char *value = NULL;
	return getString(pattern, name, 0, &value) == 0 ? (const char *)value : NULL;
}
static const char *fontFile(FcPattern *pattern) { return fontProperty(pattern, "file"); }
static const char *fontName(FcPattern *pattern) { return fontProperty(pattern, "postscriptname"); }

static FcPattern **systemFontPatterns(int *count) {
	FcConfig *config = currentConfig();
	FcFontSet *set = config ? getFonts(config, 0) : NULL; // FcSetSystem
	if (!set) return NULL;
	*count = set->nfont;
	return set->fonts;
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

var fontconfigAvailable = sync.OnceValue(func() bool { return C.loadFontconfig() != 0 })

func platformSystemFontFiles() []string {
	if !fontconfigAvailable() {
		return nil
	}
	var count C.int
	patterns := C.systemFontPatterns(&count)
	if patterns == nil || count <= 0 {
		return nil
	}
	files := make([]string, 0, count)
	for _, pattern := range unsafe.Slice(patterns, count) {
		if path := C.fontFile(pattern); path != nil {
			files = append(files, C.GoString(path))
		}
	}
	return files
}

func platformDefaultFont() (systemFontReference, bool) {
	if !fontconfigAvailable() {
		return systemFontReference{}, false
	}
	match := C.defaultFontMatch()
	if match == nil {
		return systemFontReference{}, false
	}
	defer C.releaseMatch(match)
	path := C.GoString(C.fontFile(match))
	if !isSupportedFontPath(path) || !fileExists(path) {
		return systemFontReference{}, false
	}
	return systemFontReference{path: path, face: C.GoString(C.fontName(match))}, true
}
