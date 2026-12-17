package tui

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPixelsScalesAPictureAndKeepsIt(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	src := filepath.Join(t.TempDir(), "wide.png")
	img := image.NewNRGBA(image.Rect(0, 0, 3200, 800))
	for x := range 3200 {
		img.SetNRGBA(x, 0, color.NRGBA{R: 255, A: 255})
	}
	f, _ := os.Create(src)
	png.Encode(f, img)
	f.Close()

	path, err := Pixels(src, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w, h := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])
	if w != most || h != 400 || len(b) != 8+int(w*h*4) {
		t.Errorf("got %dx%d in %d bytes, want %dx400", w, h, len(b), most)
	}
	if again, _ := Pixels(src, 0, 0); again != path {
		t.Errorf("the second call made %s, not %s", again, path)
	}
}

func TestPixelsRefusesAFileThatIsNoPicture(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	src := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(src, []byte("hello"), 0o644)
	if _, err := Pixels(src, 0, 0); err == nil {
		t.Error("a text file gave pixels")
	}
	if _, err := Pixels(filepath.Join(t.TempDir(), "gone.png"), 0, 0); err == nil {
		t.Error("a missing file gave pixels")
	}
}

func TestTrimCutsTheClearEdgesAndKeepsAMargin(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for y := 100; y < 150; y++ {
		for x := 200; x < 260; x++ {
			img.SetNRGBA(x, y, color.NRGBA{G: 255, A: 255})
		}
	}
	if got, want := trim(img).Bounds(), image.Rect(168, 68, 292, 182); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
	clear := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	if got := trim(clear).Bounds(); got != clear.Bounds() {
		t.Errorf("a clear picture became %v", got)
	}
}

func TestCheckPictureNamesWhatIsWrong(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	os.WriteFile(notes, []byte("hello"), 0o644)
	if err := CheckPicture(notes); err == nil || !strings.Contains(err.Error(), "no picture") {
		t.Errorf("a text file: %v", err)
	}
	if err := CheckPicture(filepath.Join(dir, "gone.png")); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("a missing file: %v", err)
	}
	for src, want := range map[string]kind{"a.PNG": photo, "a.html": page, "a.svg": vector, "a.mmd": diagram, "a.pdf": unknown} {
		if got := kindOf(src); got != want {
			t.Errorf("kindOf(%s) = %v, want %v", src, got, want)
		}
	}
}
