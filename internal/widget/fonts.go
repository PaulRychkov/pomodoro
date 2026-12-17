package widget

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const ellipsis = "…"

type textStyle struct {
	size  float64
	bold  bool
	color color.NRGBA
}

type faceKey struct {
	px   int
	bold bool
}

type Fonts struct {
	regular *opentype.Font
	bold    *opentype.Font
	faces   map[faceKey]font.Face
}

func LoadFonts(dir string) (*Fonts, error) {
	regular, regularErr := readFont(filepath.Join(dir, "segoeui.ttf"), goregular.TTF)
	bold, boldErr := readFont(filepath.Join(dir, "seguisb.ttf"), gomedium.TTF)
	return &Fonts{regular: regular, bold: bold, faces: map[faceKey]font.Face{}}, errors.Join(regularErr, boldErr)
}

func readFont(path string, spare []byte) (*opentype.Font, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		var f *opentype.Font
		if f, err = opentype.Parse(raw); err == nil {
			return f, nil
		}
	}
	f, spareErr := opentype.Parse(spare)
	return f, errors.Join(err, spareErr)
}

func (f *Fonts) face(st textStyle, scale float64) font.Face {
	key := faceKey{px: int(st.size*scale*64 + 0.5), bold: st.bold}
	if face, ok := f.faces[key]; ok {
		return face
	}
	source := f.regular
	if st.bold {
		source = f.bold
	}
	face, err := opentype.NewFace(source, &opentype.FaceOptions{Size: float64(key.px) / 64, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil
	}
	f.faces[key] = face
	return face
}

func (f *Fonts) draw(dst *image.RGBA, at fixed.Point26_6, s string, st textStyle, scale float64) {
	face := f.face(st, scale)
	if face == nil {
		return
	}
	d := font.Drawer{Dst: dst, Src: image.NewUniform(st.color), Face: face, Dot: at}
	d.DrawString(s)
}

func (f *Fonts) width(s string, st textStyle, scale float64) float64 {
	face := f.face(st, scale)
	if face == nil || s == "" {
		return 0
	}
	return float64(font.MeasureString(face, s)) / 64 / scale
}

func (f *Fonts) fit(s string, st textStyle, scale, limit float64) string {
	if f.width(s, st, scale) <= limit {
		return s
	}
	for len(s) > 0 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
		if f.width(s+ellipsis, st, scale) <= limit {
			return s + ellipsis
		}
	}
	return ellipsis
}

func (f *Fonts) drop() {
	for key, face := range f.faces {
		_ = face.Close()
		delete(f.faces, key)
	}
}
