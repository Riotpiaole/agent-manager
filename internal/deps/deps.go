// Package deps reports how to install the external tools agent-manager runs,
// so a missing tmux or git names the command that fixes it instead of a bare
// "not found in PATH".
package deps

import (
	"os"
	"os/exec"
	"runtime"
)

var (
	lookPath = exec.LookPath
	geteuid  = os.Geteuid
)

type manager struct {
	bin       string
	install   string
	needsRoot bool
}

// Native package managers come before brew on Linux, where a Homebrew install
// is the exception; on macOS brew is the only one of these that ships packages.
var linuxManagers = []manager{
	{"apt-get", "apt-get install ", true},
	{"dnf", "dnf install ", true},
	{"pacman", "pacman -S ", true},
	{"zypper", "zypper install ", true},
	{"apk", "apk add ", true},
	{"brew", "brew install ", false},
}

var darwinManagers = []manager{
	{"brew", "brew install ", false},
}

// Hint stays a sentence fragment so a caller can append it to an error or to a
// status line.
func Hint(tool string) string {
	return hint(runtime.GOOS, tool)
}

func hint(goos, tool string) string {
	if command := installCommand(goos, tool); command != "" {
		return "install it with: " + command
	}
	return "install " + tool + " with your package manager"
}

func installCommand(goos, tool string) string {
	candidates := linuxManagers
	if goos == "darwin" {
		candidates = darwinManagers
	}
	for _, candidate := range candidates {
		if _, err := lookPath(candidate.bin); err != nil {
			continue
		}
		if candidate.needsRoot {
			return sudoPrefix() + candidate.install + tool
		}
		return candidate.install + tool
	}
	return ""
}

// A root shell with no sudo installed is an ordinary container, and Homebrew
// refuses to run under sudo at all, so both take the command unprefixed.
func sudoPrefix() string {
	if geteuid() == 0 {
		return ""
	}
	if _, err := lookPath("sudo"); err != nil {
		return ""
	}
	return "sudo "
}
