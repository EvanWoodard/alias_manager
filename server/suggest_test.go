package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func repeat(n int, lines ...string) []string {
	var all []string
	for range n {
		all = append(all, lines...)
	}
	return all
}

func names(suggestions []suggestion) []string {
	var all []string
	for _, s := range suggestions {
		all = append(all, s.name+"="+s.command)
	}
	return all
}

func TestSuggestAliases(t *testing.T) {
	emptyPath(t, "gs")
	for _, tc := range []struct {
		name    string
		history []string
		aliases map[string]string
		want    []string
	}{
		{"the common start of commands that differ",
			[]string{`git commit -m "one"`, `git commit -m "two"`, `git commit -m 'three four'`, `git commit -m five`},
			nil, []string{"gcm=git commit -m"}},
		{"the longer command as well, if that saves more",
			slices.Concat(repeat(9, "npm run build -- --watch"), repeat(9, "npm run test")),
			nil, []string{"nrbw=npm run build -- --watch", "nrt=npm run test"}},
		{"commands with an alias already", repeat(20, "git push origin"), map[string]string{"gpo": "git push origin"}, nil},
		{"names that are taken", repeat(20, "git status"), nil, []string{"gst=git status"}},
		{"names of other aliases", repeat(20, "git status"), map[string]string{"gst": "x"}, []string{"gsta=git status"}},
		{"names that are shell words", repeat(20, "ffmpeg -i in.mov"), nil, []string{"fii=ffmpeg -i in.mov"}},
		{"names spelled out from the front", []string{"ffmpeg -i a", "ffmpeg -i b", "ffmpeg -i c", "ffmpeg -i d", "ffmpeg -i e"}, nil, []string{"ffi=ffmpeg -i"}},
		{"whole pipelines, not cut at the pipe", repeat(9, "ps aux | sort -k 3"), nil, []string{"pask=ps aux | sort -k 3"}},
		{"paths by their last part", repeat(9, "cd ~/projects/website/"), nil, []string{"cw=cd ~/projects/website/"}},
		{"rare or short commands", slices.Concat(repeat(2, "docker compose up -d"), repeat(50, "ls -la")), nil, nil},
		{"names typed before", repeat(20, "git status", "gst"), nil, []string{"gsta=git status"}},
		{"names of functions", repeat(20, "git log --oneline"), nil, []string{"glon=git log --oneline"}},
		{"commands with a longer alias", repeat(40, "docker compose up"), map[string]string{"dcup": "docker compose up"}, nil},
		{"secrets", repeat(9, "curl -u me:hunter2 example.com", "deploy --token abc", "mysql -phunter2 db", "git clone https://me:x@example.com/r",
			"docker login -u evan -p hunter2", "export GH_PAT=ghp_abc", "export OPENAI_KEY=abc", "redis-cli -a hunter2 ping", `curl -H "X-Auth-Key: abc"`,
			"heroku config:set STRIPE=sk_live_abc", "deploy to 4f9a8b7c6d5e4f3a2b1c0d9e"), nil, nil},
		{"commands that destroy", repeat(9, "rm -rf node_modules", "sudo rm -rf build", "cd /tmp/x && rm -rf *", "ls old | xargs rm -f",
			"terraform destroy -auto-approve", "kubectl delete pod web-1", "git reset --hard", "git clean -fdx"), nil, nil},
		{"substitutions, not cut inside", []string{`echo "$(date "+%F %T") one" >> log`, `echo "$(date "+%F %T") two" >> log`, `echo "$(date "+%F %T") three" >> log`, `echo "$(date "+%F %T") four" >> log`}, nil, nil},
		{"things that are not one command", repeat(9, "for f in *; do echo $f; done", "FOO=bar make all", "echo 'unclosed text", "echo one\necho two"), nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := names(suggestAliases(tc.history, tc.aliases, map[string]bool{"glo": true}))
			if !slices.Equal(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestSuggestCommand(t *testing.T) {
	emptyPath(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("HISTFILE", "")
	zsh := strings.Repeat(": 1700000000:0;git status\n", 10)
	bash := strings.Repeat("#1700000000\ndocker compose up\n", 10)
	for name, content := range map[string]string{".zsh_history": zsh, ".bash_history": bash} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		answer, want string
		fails        bool
	}{
		{"2\n", "alias gs='git status'\n", false},
		{"all\n", "alias dcu='docker compose up'\nalias gs='git status'\n", false},
		{"\n", "", false},
		{"1 3\n", "", true},
		{"", "", true},
	} {
		a, path := newTestServer(t, "")
		err := runWithInput(t, a, tc.answer, "suggest")
		if (err != nil) != tc.fails {
			t.Errorf("answer %q: error = %v", tc.answer, err)
		}
		if got := readFile(t, path); got != tc.want {
			t.Errorf("answer %q: got:\n%s\nwant:\n%s", tc.answer, got, tc.want)
		}
	}
}

func TestSuggestHandlesVeryLongCommands(t *testing.T) {
	emptyPath(t)
	line := "tar czf photos.tgz" + strings.Repeat(" photos/IMG_000000.jpg", 20000)
	// Looking at every beginning of this would take gigabytes.
	if got := names(suggestAliases(repeat(2, line), nil, nil)); len(got) > 0 {
		t.Errorf("got %d suggestions", len(got))
	}
}

func TestParseBashHistory(t *testing.T) {
	const text = "cat > x <<END\nserver here\nEND\ngit commit -m \"one\ntwo\"\nls\necho it's\nls\n"
	want := []string{"cat > x <<END\nserver here\nEND", "git commit -m \"one\ntwo\"", "ls", "echo it's", "ls", ""}
	if got := parseBashHistory(text); !slices.Equal(got, want) {
		t.Errorf("without times: got %q, want %q", got, want)
	}

	const timed = "#1700000000\ncat > x <<END\nserver here\nEND\n#1700000001\nls\n#1700000002\necho it's\n"
	want = []string{"cat > x <<END\nserver here\nEND", "ls", "echo it's\n"}
	if got := parseBashHistory(timed); !slices.Equal(got, want) {
		t.Errorf("with times: got %q, want %q", got, want)
	}
}

func TestParseZshHistory(t *testing.T) {
	// zsh writes the byte 0x83 as 0x83 0xa3. "ッ" is e3 83 83 in UTF-8.
	content := ": 1700000000:12;echo one\necho two\n: 1700000001:0;echo a\\\necho b\necho \xe3\x83\xa3\x83\xa3\n"
	got := parseZshHistory([]byte(content))
	want := []string{"echo one", "echo two", "echo a\necho b", "echo ッ", ""}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
