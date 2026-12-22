// Package bar draws ntw's bar into an image. It has no cgo or wlroots
// dependency, so it can be tested on its own.
package bar

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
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
	// Matches are what fc-match picked for each family LoadFont was
	// given; empty for NewFont.
	Matches []Match
	// scale is the font's DPI over 96. Paddings and borders, given in
	// pixels at 96 DPI, are multiplied by it (px), so a bar drawn for a
	// scaled output keeps its proportions.
	scale float64
	// glyphs are the characters drawn so far (glyph).
	glyphs map[rune]*glyph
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

// Match is the font file fontconfig picked for a family name. Family is
// the family of that file: when it differs from Requested, the requested
// font is not installed and fontconfig substituted another.
type Match struct {
	Requested string
	File      string
	Family    string
	// Err says why the file could not be used; the face is then left
	// out of the font. Go's font parser cannot read some fonts, such as
	// WenQuanYi Zen Hei.
	Err error
}

// Problem reports whether the bars may lack characters because of m: the
// font was substituted or could not be read.
func (m Match) Problem() bool { return m.Err != nil || m.Substituted() }

// Substituted reports whether fontconfig picked another family than the
// one asked for. A generic family such as "monospace" always stands for
// another, so it is never substituted.
func (m Match) Substituted() bool {
	// "monospace:lang=ja" is a fontconfig pattern: the family is the part
	// before the colon.
	fam, _, _ := strings.Cut(m.Requested, ":")
	if genericFamilies[strings.ToLower(strings.TrimSpace(fam))] {
		return false
	}
	return !strings.EqualFold(m.Requested, m.Family)
}

// genericFamilies are fontconfig's aliases and the CSS generic families
// it knows.
var genericFamilies = map[string]bool{
	"monospace": true, "mono": true, "sans-serif": true, "sans": true,
	"serif": true, "system-ui": true, "emoji": true, "math": true,
	"cursive": true, "fantasy": true,
}

func (m Match) String() string {
	switch {
	case m.Err != nil:
		return fmt.Sprintf("%s: %s (%s) cannot be read, left out: %v", m.Requested, m.Family, m.File, m.Err)
	case m.Substituted():
		return fmt.Sprintf("%s: not installed; using %s (%s)", m.Requested, m.Family, m.File)
	case !strings.EqualFold(m.Requested, m.Family):
		return fmt.Sprintf("%s: %s (%s)", m.Requested, m.Family, m.File)
	}
	return fmt.Sprintf("%s: %s", m.Requested, m.File)
}

type face struct {
	sfnt *sfnt.Font
	font.Face
}

// LoadFont resolves each family name with fc-match and loads the faces at
// sizePt points and dpi. A name may be a fontconfig pattern such as
// "monospace:lang=ja". A file that an earlier name already resolved to is
// loaded once.
//
// fc-match is used instead of linking fontconfig through cgo: it is the
// only fontconfig feature the bar needs, and it keeps this package free of
// cgo.
func LoadFont(families []string, sizePt, dpi float64) (*Font, error) {
	var sfnts []*sfnt.Font
	var matches []Match
	type fileIndex struct {
		file  string
		index int
	}
	seen := map[fileIndex]bool{}
	for _, fam := range families {
		m, index, err := fcMatch(fam)
		if err != nil {
			return nil, err
		}
		if !seen[fileIndex{m.File, index}] {
			seen[fileIndex{m.File, index}] = true
			var sf *sfnt.Font
			if sf, m.Err = parseFile(m.File, index); m.Err == nil {
				sfnts = append(sfnts, sf)
			}
		}
		matches = append(matches, m)
	}
	if len(sfnts) == 0 {
		return nil, fmt.Errorf("bar: no usable font in %q", families)
	}
	f, err := newFont(sfnts, sizePt, dpi)
	if err != nil {
		return nil, err
	}
	f.Matches = matches
	return f, nil
}

// NewFont loads faces from font file contents. indexes selects the font in
// a collection (.ttc); it is ignored for single fonts.
func NewFont(datas [][]byte, indexes []int, sizePt, dpi float64) (*Font, error) {
	if len(datas) == 0 {
		return nil, fmt.Errorf("bar: no fonts")
	}
	sfnts := make([]*sfnt.Font, len(datas))
	for i, data := range datas {
		sf, err := parse(bytes.NewReader(data), indexes[i])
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
	g, err := newFont(f.sfnts, f.sizePt, dpi)
	if err != nil {
		return nil, err
	}
	g.Matches = f.Matches
	return g, nil
}

// SizePt is the size the font was loaded at, in points.
func (f *Font) SizePt() float64 { return f.sizePt }

func newFont(sfnts []*sfnt.Font, sizePt, dpi float64) (*Font, error) {
	f := &Font{sfnts: sfnts, sizePt: sizePt, scale: dpi / 96, glyphs: map[rune]*glyph{}}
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

// parseFile parses the font at index in a font file. The font reads the
// parts it needs from the file when it needs them, instead of ntw holding
// the whole file in memory: a CJK font is 20 MB, of which the bars use a
// few hundred characters.
//
// The file therefore stays open; the garbage collector closes it once the
// font is no longer used. A package upgrade puts a new file in place of
// the old one, which stays readable here until then.
func parseFile(path string, index int) (*sfnt.Font, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	sf, err := parse(file, index)
	if err != nil {
		file.Close()
		return nil, err
	}
	return sf, nil
}

func parse(src io.ReaderAt, index int) (*sfnt.Font, error) {
	if c, err := opentype.ParseCollectionReaderAt(src); err == nil && c.NumFonts() > 1 {
		return c.Font(index)
	}
	return opentype.ParseReaderAt(src)
}

// fcMatch returns the file fontconfig picks for family, with the family
// of that file, and the index of the font in the file.
func fcMatch(family string) (Match, int, error) {
	out, err := exec.Command("fc-match", "-f", "%{file}\\n%{index}\\n%{family[0]}", family).Output()
	if err != nil {
		return Match{}, 0, fmt.Errorf("bar: fc-match %q: %w", family, err)
	}
	return parseFcMatch(family, string(out))
}

// parseFcMatch parses fc-match's output for the format fcMatch gives it:
// file, index and family, one per line.
func parseFcMatch(family, out string) (Match, int, error) {
	f := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(f) != 3 || f[0] == "" {
		return Match{}, 0, fmt.Errorf("bar: fc-match %q: unexpected output %q", family, out)
	}
	index, err := strconv.Atoi(f[1])
	if err != nil {
		return Match{}, 0, fmt.Errorf("bar: fc-match %q: unexpected output %q", family, out)
	}
	return Match{Requested: family, File: f[0], Family: f[2]}, index, nil
}

// glyph is one character as the font draws it.
type glyph struct {
	mask image.Alpha // its shape, around a dot at (0, 0); empty for none
	adv  fixed.Int26_6
	// width is adv as TextWidth counts it: 0 when no face has the
	// character.
	width fixed.Int26_6
}

// maxGlyphs bounds the cache of glyph: far more than the bars show at a
// time, a few hundred bytes each. Titles can hold any character, so the
// cache would otherwise grow as long as ntw runs.
const maxGlyphs = 2048

// glyph returns r as the first face that has it draws it. Each character
// is rasterized once and then kept: reading its outline and filling it
// takes most of the time of drawing a bar, and a bar is drawn again each
// time a title or the clock changes.
//
// One shape serves every position, as the text always starts on a whole
// pixel and full hinting rounds the advances to whole pixels.
func (f *Font) glyph(r rune) *glyph {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	g := &glyph{}
	fc := f.faceFor(r)
	dr, mask, mp, adv, ok := fc.Glyph(fixed.Point26_6{}, r)
	g.adv = adv
	if ok && !dr.Empty() {
		// The face draws the next glyph into the same mask: copy it.
		g.mask = *image.NewAlpha(dr)
		draw.Draw(&g.mask, dr, mask, mp, draw.Src)
	}
	if adv, ok := fc.GlyphAdvance(r); ok {
		g.width = adv
	}
	if len(f.glyphs) >= maxGlyphs {
		clear(f.glyphs)
	}
	f.glyphs[r] = g
	return g
}

// faceFor returns the first face that has a glyph for r, or the first face
// when none has.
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
