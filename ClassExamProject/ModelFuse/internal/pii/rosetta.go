package pii

import (
	"modelfuse/internal/rosetta"
	"modelfuse/internal/winarm"
)

// translated says modelfuse runs under Rosetta: an Intel build on Apple
// silicon. Tests replace it.
var translated = rosetta.Translated

// emulated says modelfuse runs under Windows on Arm's x64 emulation: an x64
// build on an Arm64 computer. Tests replace it.
var emulated = winarm.Emulated
