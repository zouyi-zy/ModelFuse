//go:build linux && cgo && !nogui

package fonts

/*
#cgo pkg-config: fontconfig
#include <fontconfig/fontconfig.h>

static FcFontSet *modelfuseFonts(void) {
    FcPattern *pattern = FcPatternCreate();
    if (!pattern) return NULL;
    FcPatternAddBool(pattern, FC_SCALABLE, FcTrue);
    FcObjectSet *objects = FcObjectSetBuild(FC_FAMILY, FC_STYLE, FC_WEIGHT, FC_SLANT, FC_WIDTH, NULL);
    if (!objects) { FcPatternDestroy(pattern); return NULL; }
    FcFontSet *fonts = FcFontList(NULL, pattern, objects);
    FcObjectSetDestroy(objects);
    FcPatternDestroy(pattern);
    return fonts;
}
static FcPattern *modelfuseFontAt(FcFontSet *set, int i) { return set->fonts[i]; }
static const char *modelfuseFontString(FcPattern *font, const char *key) {
    FcChar8 *value = NULL;
    return FcPatternGetString(font, key, 0, &value) == FcResultMatch ? (const char *)value : "";
}
static double modelfuseFontNumber(FcPattern *font, const char *key, double fallback) {
    FcValue value;
    if (FcPatternGet(font, key, 0, &value) != FcResultMatch) return fallback;
    if (value.type == FcTypeInteger) return value.u.i;
    if (value.type == FcTypeDouble) return value.u.d;
    return fallback;
}
static const char *modelfuseFontFamily(FcPattern *f) { return modelfuseFontString(f, FC_FAMILY); }
static const char *modelfuseFontStyle(FcPattern *f) { return modelfuseFontString(f, FC_STYLE); }
static double modelfuseFontWeight(FcPattern *f) { return modelfuseFontNumber(f, FC_WEIGHT, -1); }
static double modelfuseFontSlant(FcPattern *f) { return modelfuseFontNumber(f, FC_SLANT, FC_SLANT_ROMAN); }
static double modelfuseFontWidth(FcPattern *f) { return modelfuseFontNumber(f, FC_WIDTH, 100); }
*/
import "C"

import "errors"

const Available = true

func installed() ([]Face, error) {
	set := C.modelfuseFonts()
	if set == nil {
		return nil, errors.New("Fontconfig could not list installed fonts")
	}
	defer C.FcFontSetDestroy(set)
	faces := make([]Face, 0, int(set.nfont))
	for i := C.int(0); i < set.nfont; i++ {
		font := C.modelfuseFontAt(set, i)
		// A variable font's range is not a named instance. Its enumerated
		// named instances have numeric weights and are included normally.
		weight := C.modelfuseFontWeight(font)
		if weight < 0 {
			continue
		}
		style := "normal"
		switch int(C.modelfuseFontSlant(font)) {
		case C.FC_SLANT_ITALIC:
			style = "italic"
		case C.FC_SLANT_OBLIQUE:
			style = "oblique"
		}
		faces = append(faces, Face{
			Family: C.GoString(C.modelfuseFontFamily(font)),
			Name:   C.GoString(C.modelfuseFontStyle(font)),
			Weight: float64(C.FcWeightToOpenTypeDouble(weight)),
			Style:  style, Stretch: float64(C.modelfuseFontWidth(font)),
		})
	}
	return faces, nil
}
