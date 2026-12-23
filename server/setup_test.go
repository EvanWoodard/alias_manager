package server

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBashStartupFiles(t *testing.T) {
	for _, tc := range []struct {
		name, goos string
		files      map[string]string
		want       []string
	}{
		{"linux", "linux", nil, []string{".bashrc"}},
		{"new mac", "darwin", nil, []string{".bashrc", ".bash_profile"}},
		{"mac with a .profile", "darwin", map[string]string{".profile": "x=1"}, []string{".bashrc", ".profile"}},
		{"mac that loads .bashrc already", "darwin", map[string]string{".bash_profile": ". ~/.bashrc", ".profile": ""}, []string{".bashrc"}},
		{"mac that loads .bashrc if it exists", "darwin", map[string]string{".bash_profile": "if [ -f \"$HOME/.bashrc\" ]; then\n  source \"$HOME/.bashrc\"\nfi\n"}, []string{".bashrc"}},
		{"mac that loads .bashrc on one line", "darwin", map[string]string{".bash_profile": "[ -r ~/.bashrc ] && . ~/.bashrc"}, []string{".bashrc"}},
		{"mac that only mentions .bashrc", "darwin", map[string]string{".bash_profile": "# source ~/.bashrc\nalias rc='vim ~/.bashrc'\n. /etc/bashrc\n"}, []string{".bashrc", ".bash_profile"}},
	} {
		home := t.TempDir()
		for name, content := range tc.files {
			if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if got := bashStartupFiles(home, tc.goos); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSetupShells(t *testing.T) {
	for _, tc := range []struct {
		name, shell, zshrc string
		want               []string
	}{
		{"zsh", "/bin/zsh", "", []string{".zshrc"}},
		{"unknown", "", "", []string{".zshrc"}},
		{"bash", "/usr/bin/bash", "", []string{".bashrc"}},
		{"bash with a zsh that was set up", "/usr/bin/bash", ImportAlias, []string{".bashrc", ".zshrc"}},
	} {
		home := t.TempDir()
		t.Setenv("SHELL", tc.shell)
		if tc.zshrc != "" {
			if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(tc.zshrc), 0644); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			SetupShells(home)
		}
		for _, file := range []string{".bashrc", ".zshrc"} {
			got, _ := os.ReadFile(filepath.Join(home, file))
			want := ""
			if slices.Contains(tc.want, file) {
				want = map[string]string{".bashrc": ImportBash, ".zshrc": ImportAlias + ImportReload}[file]
			}
			if string(got) != want {
				t.Errorf("%s: %s is %q, want %q", tc.name, file, got, want)
			}
		}
	}
}
