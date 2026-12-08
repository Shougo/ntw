// Package bar draws ntw's bar into an image. It has no cgo or wlroots
// dependency, so it can be tested on its own.
package bar

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// Font is a list of faces tried in order for every character: the first
// face that has a glyph for it draws it. This is how the bar shows Latin
// text in the main font, Japanese window titles in a CJK font and symbols
// such as ⛁ ⚡ ☻ in a third font.
type Font struct {
	faces []face
	// sfnts and sizePt are kept so that AtDPI can make the faces again
	// without finding and parsing the font files again.
	sfnts  []*sfnt.Font
	sizePt float64
	// scale is the font's DPI over 96. Paddings and borders, given in
	// pixels at 96 DPI, are multiplied by it (px), so a bar drawn for a
	// scaled output keeps its proportions.
	scale float64
}

// px converts a length in pixels at 96 DPI to pixels at the font's DPI;
// a nonzero length stays at least 1.
func (f *Font) px(n int) int {
	if f.scale <= 0 {
		return n
	}
	v := int(math.Round(float64(n) * f.scale))
	if n > 0 && v < 1 {
		v = 1
	}
	return v
}

type face struct {
	sfnt *sfnt.Font
	font.Face
}

// LoadFont resolves each family name with fc-match and loads the faces at
// sizePt points and dpi.
//
// fc-match is used instead of linking fontconfig through cgo: it is the
// only fontconfig feature the bar needs, and it keeps this package free of
// cgo.
func LoadFont(families []string, sizePt, dpi float64) (*Font, error) {
	var datas [][]byte
	var indexes []int
	for _, fam := range families {
		path, index, err := fcMatch(fam)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		datas = append(datas, data)
		indexes = append(indexes, index)
	}
	return NewFont(datas, indexes, sizePt, dpi)
}

// NewFont loads faces from font file contents. indexes selects the font in
// a collection (.ttc); it is ignored for single fonts.
func NewFont(datas [][]byte, indexes []int, sizePt, dpi float64) (*Font, error) {
	if len(datas) == 0 {
		return nil, fmt.Errorf("bar: no fonts")
	}
	sfnts := make([]*sfnt.Font, len(datas))
	for i, data := range datas {
		sf, err := parse(data, indexes[i])
		if err != nil {
			return nil, err
		}
		sfnts[i] = sf
	}
	return newFont(sfnts, sizePt, dpi)
}

// AtDPI returns the same fonts at another DPI. It reuses the parsed fonts:
// no fc-match and no file reads, so following an output's scale is cheap.
func (f *Font) AtDPI(dpi float64) (*Font, error) {
	return newFont(f.sfnts, f.sizePt, dpi)
}

func newFont(sfnts []*sfnt.Font, sizePt, dpi float64) (*Font, error) {
	f := &Font{sfnts: sfnts, sizePt: sizePt, scale: dpi / 96}
	for _, sf := range sfnts {
		fc, err := opentype.NewFace(sf, &opentype.FaceOptions{
			Size:    sizePt,
			DPI:     dpi,
			Hinting: font.HintingFull,
		})
		if err != nil {
			return nil, err
		}
		f.faces = append(f.faces, face{sfnt: sf, Face: fc})
	}
	return f, nil
}

func parse(data []byte, index int) (*sfnt.Font, error) {
	if c, err := opentype.ParseCollection(data); err == nil && c.NumFonts() > 1 {
		return c.Font(index)
	}
	return opentype.Parse(data)
}

// fcMatch returns the file and the index in it of the font fontconfig picks
// for family.
func fcMatch(family string) (string, int, error) {
	out, err := exec.Command("fc-match", "-f", "%{file}:%{index}", family).Output()
	if err != nil {
		return "", 0, fmt.Errorf("bar: fc-match %q: %w", family, err)
	}
	s := strings.TrimSpace(string(out))
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return "", 0, fmt.Errorf("bar: fc-match %q: unexpected output %q", family, s)
	}
	index, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return "", 0, fmt.Errorf("bar: fc-match %q: unexpected output %q", family, s)
	}
	return s[:i], index, nil
}

// faceFor returns the first face that has a glyph for r, or the first face
// when none has (it then draws its "missing glyph" box).
func (f *Font) faceFor(r rune) font.Face {
	var buf sfnt.Buffer
	for _, fc := range f.faces {
		if i, err := fc.sfnt.GlyphIndex(&buf, r); err == nil && i != 0 {
			return fc.Face
		}
	}
	return f.faces[0].Face
}

// metrics of the first face decide the line height.
func (f *Font) metrics() font.Metrics {
	return f.faces[0].Metrics()
}
