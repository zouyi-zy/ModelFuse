package library

// modelfuse's own MCP servers on whichever computer reads the library (#1439).
// InstallServer gives modelfuse-image this modelfuse's binary by full path, and
// that path is right only here: a library carried to another computer (a
// WebDAV or S3 sync, a backup put back) came with C:\Users\…\Downloads\
// modelfuse-windows-amd64.exe on a Mac, or a Mac's app on Windows, and a
// modelfuse moved out of Downloads left its old path behind. Agents were
// given a program that isn't there, and the page said it can't start.
//
// So a server that is modelfuse's own — `mcp …` run by a program named
// modelfuse — and whose program isn't on this computer is pointed at this
// modelfuse as the library is read (heal), and a carried library names
// modelfuse's own as plain "modelfuse" (Collect), which each computer reads as
// its own. Two computers then carry the same library, and a sync doesn't
// write one's path over the other's each time. A modelfuse program that is
// there (another build kept beside this one) is the user's pick and stays;
// a server run by any other program is never touched.

import (
	"os"
	"path/filepath"
	"strings"

	"modelfuse/internal/update"
)

// selfExe is this modelfuse by a path that stays put; a var for tests.
var selfExe = update.Program

// ownServer is whether s is modelfuse's own: `mcp …` run by a modelfuse binary,
// this computer's or another's.
func ownServer(s *Server) bool {
	return !s.Remote() && len(s.Args) > 0 && s.Args[0] == "mcp" && modelfuseBinary(s.Command)
}

// modelfuseBinary is whether cmd names a modelfuse program, by a path of any
// system's: modelfuse, modelfuse.exe, modelfuse-windows-amd64.exe, the AppImage.
func modelfuseBinary(cmd string) bool {
	base := strings.ToLower(cmd[strings.LastIndexAny(cmd, `/\`)+1:])
	base = strings.TrimSuffix(base, ".exe")
	return base == modelfuseCommand || strings.HasPrefix(base, modelfuseCommand+"-")
}

// runsHere is whether cmd is a program by full path on this computer.
func runsHere(cmd string) bool {
	if !filepath.IsAbs(cmd) {
		return false
	}
	fi, err := os.Stat(cmd)
	return err == nil && !fi.IsDir()
}

// heal points modelfuse's own servers whose program isn't here at this modelfuse.
func (l *Library) heal() {
	l.healMarketLines() // a market server's line that never started (market_launch.go)
	exe := ""
	for _, s := range l.MCP {
		if s == nil || !ownServer(s) || runsHere(s.Command) {
			continue
		}
		if exe == "" {
			e, err := selfExe()
			if err != nil || e == "" {
				return
			}
			exe = e
		}
		s.Command = exe
	}
}

// carried is s as another computer is given it: modelfuse's own by name.
func carried(s *Server) *Server {
	c := *s
	if ownServer(s) {
		c.Command = modelfuseCommand
	}
	return &c
}
