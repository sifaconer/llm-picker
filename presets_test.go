package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// withPresets writes content to a temp models.ini and points presetPath at it.
func withPresets(t *testing.T, content string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "models.ini")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	old := presetPath
	presetPath = p
	t.Cleanup(func() { presetPath = old })
}

func TestReadPresets(t *testing.T) {
	cases := []struct {
		name string
		ini  string
		want []preset
	}{
		{
			name: "global section is skipped",
			ini: `[*]
ctx-size = 40960
model = /should/not/leak.gguf

[a]
model = /m/a.gguf
`,
			want: []preset{{Name: "a", File: "/m/a.gguf"}},
		},
		{
			name: "comments right above a section become its description",
			ini: `; Fastest · ~120 tok/s
[gpt-oss]
model = /m/gpt.gguf
`,
			want: []preset{{Name: "gpt-oss", Desc: "Fastest · ~120 tok/s", File: "/m/gpt.gguf"}},
		},
		{
			name: "multi-line comments are joined, hash comments work too",
			ini: `; line one
# line two
[x]
model = /m/x.gguf
`,
			want: []preset{{Name: "x", Desc: "line one line two", File: "/m/x.gguf"}},
		},
		{
			name: "a blank line detaches a comment from the section",
			ini: `; file header, not a description

[x]
model = /m/x.gguf
`,
			want: []preset{{Name: "x", File: "/m/x.gguf"}},
		},
		{
			name: "comments inside a section do not leak to the next one",
			ini: `[a]
model = /m/a.gguf
; note about a's flags
ubatch-size = 4096
[b]
model = /m/b.gguf
`,
			want: []preset{{Name: "a", File: "/m/a.gguf"}, {Name: "b", File: "/m/b.gguf"}},
		},
		{
			name: "whitespace around names, keys and values is trimmed",
			ini: "  [ spaced ]  \n  model   =   /m/s.gguf  \n",
			want: []preset{{Name: "spaced", File: "/m/s.gguf"}},
		},
		{
			name: "values containing = and JSON are kept intact; only model sets File",
			ini: `[q]
chat-template-kwargs = {"enable_thinking":false}
model = /m/q=1.gguf
mmproj = /m/proj.gguf
`,
			want: []preset{{Name: "q", File: "/m/q=1.gguf"}},
		},
		{
			name: "section without model has empty File, order is preserved",
			ini: `[z]
[a]
model = /m/a.gguf
`,
			want: []preset{{Name: "z"}, {Name: "a", File: "/m/a.gguf"}},
		},
		{
			name: "CRLF line endings",
			ini:  "; desc\r\n[w]\r\nmodel = /m/w.gguf\r\n",
			want: []preset{{Name: "w", Desc: "desc", File: "/m/w.gguf"}},
		},
		{
			name: "empty file",
			ini:  "",
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withPresets(t, tc.ini)
			got, err := readPresets()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %#v\nwant %#v", got, tc.want)
			}
		})
	}
}

func TestReadPresetsMissingFile(t *testing.T) {
	old := presetPath
	presetPath = filepath.Join(t.TempDir(), "nope.ini")
	t.Cleanup(func() { presetPath = old })
	_, err := readPresets()
	if err == nil || !strings.Contains(err.Error(), "nope.ini") {
		t.Fatalf("want an error naming the file, got %v", err)
	}
}

// The example shipped in the repo must stay parseable and complete.
func TestExamplePresets(t *testing.T) {
	old := presetPath
	presetPath = "examples/models.ini"
	t.Cleanup(func() { presetPath = old })
	ps, err := readPresets()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) == 0 {
		t.Fatal("example has no presets")
	}
	seen := map[string]bool{}
	for _, p := range ps {
		if seen[p.Name] {
			t.Errorf("duplicate preset %q", p.Name)
		}
		seen[p.Name] = true
		if p.File == "" {
			t.Errorf("preset %q has no model =", p.Name)
		}
		if p.Desc == "" {
			t.Errorf("preset %q has no description comment", p.Name)
		}
	}
}
