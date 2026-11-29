package api

import "testing"

func TestAssText(t *testing.T) {
	for in, want := range map[string]string{
		"Hello &amp; <i>you</i>":        `Hello & {\i1}you{\i0}`,
		"Two\nlines <font x>red</font>": `Two\Nlines red`,
		"{not a tag}":                   "(not a tag)",
	} {
		if got := assText(in); got != want {
			t.Errorf("assText(%q) = %q, want %q", in, got, want)
		}
	}

	if assColour("#ffe14d") != "&H004DE1FF" || assTime(3725.256) != "1:02:05.26" ||
		assTime(-1) != "0:00:00.00" {
		t.Error("assColour/assTime")
	}

	// Checked against ffmpeg: it reads the file at such a path.
	if p := ffFilterPath("/c/a:b's [x],y.ass"); p != `/c/a\\:b\\\'s \[x\]\,y.ass` {
		t.Errorf("ffFilterPath: %s", p)
	}

	if !subSettingAllowed(settingSubColor, "cyan") || subSettingAllowed(settingSubSize, "giant") ||
		!subSettingAllowed(settingSubBurn, "") {
		t.Error("subSettingAllowed")
	}
}
