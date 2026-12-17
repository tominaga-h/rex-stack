package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestColorsInReadsTheTerminalsAnswers(t *testing.T) {
	answers := []byte("\x1b]11;rgb:1a1a/1a1a/2828\x1b\\\x1b]10;rgb:e4/e2/f4\x07\x1b[?62;22c")
	bg, fg := colorsIn(answers)
	if bg != "#1a1a28" || fg != "#e4e2f4" {
		t.Errorf("got %s and %s, want #1a1a28 and #e4e2f4", bg, fg)
	}
	if bg, fg := colorsIn([]byte("\x1b[?62;22c")); bg != "" || fg != "" {
		t.Errorf("a terminal that answers no colors gave %q and %q", bg, fg)
	}
}

func TestColorsAreDarkerOnALightBackground(t *testing.T) {
	if c := colorsOf("#1a1a28", "#e4e2f4"); c.Scheme != "dark" || c.Accent != darkHues[0] {
		t.Errorf("dark: %+v", c)
	}
	if c := colorsOf("#fafafa", "#202020"); c.Scheme != "light" || c.Accent != lightHues[0] {
		t.Errorf("light: %+v", c)
	}
	if got := mix(parseHex("#000000"), parseHex("#ffffff"), 0.5); got != "#808080" {
		t.Errorf("mix: %s", got)
	}
}

func TestTheSheetKeepsTheLastColors(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := writeSheet(colorsOf("#fafafa", "#202020")); err != nil {
		t.Fatal(err)
	}
	if err := ensureSheet(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(SheetPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "--bg: #fafafa;") || !strings.Contains(string(b), "--scheme: light;") {
		t.Errorf("the sheet lost the last colors:\n%s", b[:400])
	}
	if filepath.Dir(SheetPath()) != stateDir() {
		t.Error("the sheet is not in the state folder")
	}
}
