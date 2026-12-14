package rime

import "testing"

func TestClassifyPath(t *testing.T) {
	manifest := NormalizeManifestSet([]string{
		"./rime_ice.schema.yaml",
		"cn_dicts/8105.dict.yaml",
		"en_dicts/en.dict.yaml",
		"lua/date_translator.lua",
		"opencc/emoji.json",
		// Poisoned manifest entries must NEVER override protected categories or traversal guards
		"default.custom.yaml",
		"custom_phrase.txt",
		"rime_ice.userdb/LOCK",
		"user.yaml",
		"installation.yaml",
		"build/default.yaml",
		"../outside.yaml",
		"/etc/passwd",
	})

	cases := []struct {
		rel          string
		want         FileCategory
		canOverwrite bool
		canDelete    bool
		protected    bool
	}{
		{"rime_ice.schema.yaml", CategoryUpstream, true, true, false},
		{"RIME_ICE.SCHEMA.YAML", CategoryUpstream, true, true, false},
		{"cn_dicts/8105.dict.yaml", CategoryUpstream, true, true, false},
		{"en_dicts/en.dict.yaml", CategoryUpstream, true, true, false},
		{"lua/date_translator.lua", CategoryUpstream, true, true, false},
		{"opencc/emoji.json", CategoryUpstream, true, true, false},

		{"default.custom.yaml", CategoryPatch, false, false, true},
		{"SQUIRREL.CUSTOM.YAML", CategoryPatch, false, false, true},
		{"rime_ice.custom.yaml", CategoryPatch, false, false, true},

		{"custom_phrase.txt", CategoryPhrase, false, false, true},
		{"CUSTOM_PHRASE.TXT", CategoryPhrase, false, false, true},
		{"custom_phrase_double.txt", CategoryPhrase, false, false, true},

		{"rime_ice.userdb", CategoryUserDB, false, false, true},
		{"RIME_ICE.USERDB/LOCK", CategoryUserDB, false, false, true},
		{"rime_ice.userdb/000001.ldb", CategoryUserDB, false, false, true},

		{"user.yaml", CategoryState, false, false, true},
		{"USER.YAML", CategoryState, false, false, true},
		{"installation.yaml", CategoryState, false, false, true},

		// P0-3: build/ MUST be protected (never overwritten or deleted by updater)
		{"build", CategoryGenerated, false, false, true},
		{"BUILD/default.yaml", CategoryGenerated, false, false, true},
		{"build/squirrel.yaml", CategoryGenerated, false, false, true},

		// Unknown & traversal / absolute paths rejected as protected CategoryUnknown
		{".git/HEAD", CategoryUnknown, false, false, true},
		{"my_extra.dict.yaml", CategoryUnknown, false, false, true},
		{"trash/broken.yaml", CategoryUnknown, false, false, true},
		{"../outside.yaml", CategoryUnknown, false, false, true},
		{"cn_dicts/../../escape.yaml", CategoryUnknown, false, false, true},
		{"/etc/passwd", CategoryUnknown, false, false, true},
	}

	for _, tc := range cases {
		got := ClassifyPath(tc.rel, manifest)
		if got != tc.want {
			t.Errorf("ClassifyPath(%q) = %q, want %q", tc.rel, got, tc.want)
		}
		if CanOverwrite(got) != tc.canOverwrite {
			t.Errorf("CanOverwrite(%q) = %v, want %v", got, CanOverwrite(got), tc.canOverwrite)
		}
		if CanDelete(got) != tc.canDelete {
			t.Errorf("CanDelete(%q) = %v, want %v", got, CanDelete(got), tc.canDelete)
		}
		if IsProtected(got) != tc.protected {
			t.Errorf("IsProtected(%q) = %v, want %v", got, IsProtected(got), tc.protected)
		}
	}
}
