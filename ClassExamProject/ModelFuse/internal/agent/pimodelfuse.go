package agent

import (
	"encoding/json"
	"os"

	"modelfuse/internal/edit"
	"modelfuse/internal/lazyre"
)

// piModelFuseExt matches a Pi package source for the pi-modelfuse extension:
// npm:pi-modelfuse, npm:pi-modelfuse@0.1.6, or a path or git source ending in it.
var piModelFuseExt = lazyre.New(`(^|[:/\\])pi-modelfuse(@[^/\\]*)?(#.*)?$`)

// piModelFuseInstalled says Pi's settings.json lists the pi-modelfuse extension
// in "packages". It serves provider "modelfuse" from modelfuse's live catalog,
// and warns at every start while models.json also names providers.modelfuse:
// that block gives every model one baseUrl and a frozen list. A settings
// file that can't be read is unknown, so not installed.
func piModelFuseInstalled(settings string) bool {
	raw, err := os.ReadFile(settings)
	if err != nil {
		return false
	}
	var s struct {
		Packages []json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(edit.TrimBOM(raw), &s) != nil {
		return false
	}
	for _, p := range s.Packages {
		var src string
		if json.Unmarshal(p, &src) != nil {
			var o struct {
				Source string `json:"source"`
			}
			if json.Unmarshal(p, &o) != nil {
				continue
			}
			src = o.Source
		}
		if piModelFuseExt.MatchString(src) {
			return true
		}
	}
	return false
}

// dropPiBlock takes modelfuse's own providers.modelfuse out of models.json, the
// rest of the file as it was, after keeping a copy of the file beside it
// (models.json.before-pi-modelfuse, the first one kept). off is wiringOff for
// the block: "" says it points at this gateway with modelfuse's key, so it is
// modelfuse's; any other block is the user's and stays.
func dropPiBlock(modelsPath string, off func() string) error {
	if _, has := edit.GetJSON(modelsPath, "providers."+modelfuseID); !has || off() != "" {
		return nil
	}
	if raw, err := os.ReadFile(modelsPath); err == nil {
		if _, e := os.Stat(modelsPath + ".before-pi-modelfuse"); e != nil {
			if err := edit.WriteAtomic(modelsPath+".before-pi-modelfuse", raw); err != nil {
				return err
			}
		}
	}
	return edit.DelJSON(modelsPath, "providers."+modelfuseID)
}
