package deps

import (
	"errors"
	"testing"
)

func stubPath(t *testing.T, euid int, present ...string) {
	t.Helper()
	found := make(map[string]bool, len(present))
	for _, name := range present {
		found[name] = true
	}
	originalLookPath, originalGeteuid := lookPath, geteuid
	lookPath = func(name string) (string, error) {
		if found[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	geteuid = func() int { return euid }
	t.Cleanup(func() { lookPath, geteuid = originalLookPath, originalGeteuid })
}

func TestInstallCommandPrefersNativeManagerOverBrew(t *testing.T) {
	stubPath(t, 501, "brew", "apt-get", "sudo")
	if got, want := installCommand("linux", "tmux"), "sudo apt-get install tmux"; got != want {
		t.Fatalf("installCommand = %q, want %q", got, want)
	}
}

func TestInstallCommandAsRootSkipsSudo(t *testing.T) {
	stubPath(t, 0, "apt-get", "sudo")
	if got, want := installCommand("linux", "tmux"), "apt-get install tmux"; got != want {
		t.Fatalf("installCommand = %q, want %q", got, want)
	}
}

func TestInstallCommandWithoutSudoInstalledSkipsIt(t *testing.T) {
	stubPath(t, 501, "apt-get")
	if got, want := installCommand("linux", "tmux"), "apt-get install tmux"; got != want {
		t.Fatalf("installCommand = %q, want %q", got, want)
	}
}

func TestInstallCommandNeverSudoesBrew(t *testing.T) {
	stubPath(t, 501, "brew", "sudo")
	if got, want := installCommand("linux", "tmux"), "brew install tmux"; got != want {
		t.Fatalf("installCommand = %q, want %q", got, want)
	}
}

func TestInstallCommandOnDarwinUsesBrew(t *testing.T) {
	stubPath(t, 501, "brew", "apt-get", "sudo")
	if got, want := installCommand("darwin", "git"), "brew install git"; got != want {
		t.Fatalf("installCommand = %q, want %q", got, want)
	}
}

func TestHintFallsBackWithoutAKnownManager(t *testing.T) {
	stubPath(t, 501)
	if got, want := hint("linux", "tmux"), "install tmux with your package manager"; got != want {
		t.Fatalf("hint = %q, want %q", got, want)
	}
}

func TestHintNamesTheCommand(t *testing.T) {
	stubPath(t, 501, "pacman", "sudo")
	if got, want := hint("linux", "tmux"), "install it with: sudo pacman -S tmux"; got != want {
		t.Fatalf("hint = %q, want %q", got, want)
	}
}
