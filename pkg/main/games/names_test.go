package games

import (
	"slices"
	"testing"
)

func TestParseName(t *testing.T) {
	for file, want := range map[string]Name{
		"Super Mario World (USA).sfc":                                   {Title: "Super Mario World", Region: "USA"},
		"Mario Kart 64 (U) [!].z64":                                     {Title: "Mario Kart 64", Region: "USA", Flags: []string{"verified"}},
		"'96 Zenkoku Koukou Soccer Senshuken (J) [h1C].sfc":             {Title: "'96 Zenkoku Koukou Soccer Senshuken", Region: "Japan", Flags: []string{"hack"}},
		"003 by Richard Nixon (2011-06-03) (SMW1 Hack) [b1].sfc":        {Title: "003 by Richard Nixon", Year: 2011, Flags: []string{"hack", "bad"}},
		"Legend of Zelda, The - A Link to the Past (Europe) (Beta).sfc": {Title: "The Legend of Zelda - A Link to the Past", Region: "Europe", Flags: []string{"beta"}},
		"1942 - The Pacific Air War Gold (1994).zip":                    {Title: "1942 - The Pacific Air War Gold", Year: 1994},
		"Pokemon - Rote Edition (Germany) (SGB Enhanced).gb":            {Title: "Pokemon - Rote Edition", Region: "Germany"},
		"Chrono Trigger (U) [T+Ger1.0].smc":                             {Title: "Chrono Trigger", Region: "USA", Flags: []string{"translation"}},
		"Tetris (World) (Rev 1).gb":                                     {Title: "Tetris", Region: "World"},
		"Somari (Unl).nes":                                              {Title: "Somari", Flags: []string{"unlicensed"}},
	} {
		got := ParseName(file)
		if got.Title != want.Title || got.Region != want.Region || got.Year != want.Year ||
			!slices.Equal(got.Flags, want.Flags) {
			t.Errorf("%s:\n got %+v\nwant %+v", file, got, want)
		}
	}
}

func TestSystemOf(t *testing.T) {
	for folder, want := range map[string]string{
		"snes": "snes", "segaMD": "segaMD", "Mega Drive": "segaMD", "gbc": "gbc", "colecovision": "coleco", "eXoWin3x": "windows",
		"config": "", "main": "", "_new": "",
	} {
		s := SystemOf(folder)
		got := ""
		if s != nil {
			got = s.ID
		}

		if got != want {
			t.Errorf("%s: %q, want %q", folder, got, want)
		}
	}

	if SystemByID("gbc").EJS != "gb" || SystemByID("windows").EJS != "" ||
		!SystemByID("dos").Threads {
		t.Error("EmulatorJS systems")
	}
}
