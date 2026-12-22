package compositor

import (
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"

	"github.com/Shougo/ntw/bar"
)

// The bars' font: loading it, following the output's scale, and the
// "bar font" command.

// Default bar font: the system's monospace font, a monospace font that
// fontconfig picks for Japanese titles, and DejaVu Sans for the symbols
// i3status-rs prints. Generic names work wherever fontconfig is set up;
// without a Japanese font the second resolves to the first. "bar font"
// changes it.
var (
	barFonts  = []string{"monospace", "monospace:lang=ja", "DejaVu Sans"}
	barSizePt = 12.0
	barDPI    = 96.0
)

// useFont makes f, loaded at barDPI, the bars' font. The next
// syncBarScale makes it again for the output's scale. A family that is
// not installed or cannot be read is logged: the font fontconfig picks
// instead may lack the characters the bars need.
func (b *bars) useFont(f *bar.Font) {
	b.font = f
	b.scale = 1
	b.height = bar.Height(f)
	for _, m := range f.Matches {
		if m.Problem() {
			log.Printf("ntw: bar font %v", m)
		}
	}
}

// setScale prepares the bars for an output scale. They are drawn at the
// output's pixel density, with a font sized for it, and shown at their
// logical size, so they stay sharp at 1.25 or 2. height is the logical
// height.
func (b *bars) setScale(scale float64) {
	if b.font == nil || scale <= 0 || scale == b.scale {
		return
	}
	f, err := b.font.AtDPI(barDPI * scale)
	if err != nil {
		log.Printf("ntw: bar font at scale %g: %v", scale, err)
		return
	}
	b.font = f
	b.scale = scale
	b.height = int(math.Ceil(float64(bar.Height(f)) / scale))
}

// syncBarScale follows the primary output's scale.
func (s *Server) syncBarScale() {
	if s.bar != nil && s.primary != nil && s.primary.wlr != nil {
		s.bar.setScale(float64(s.primary.wlr.scale))
	}
}

// setBarFont applies "bar font" and resizes windows to the new bar
// height.
func (s *Server) setBarFont(families []string, size float64) error {
	if s.bar == nil {
		return fmt.Errorf("no bars")
	}
	if err := s.bar.setFont(families, size); err != nil {
		return err
	}
	s.arrange() // also redraws the bars
	return nil
}

// setFont loads the bars' font again: families replaces the font list
// unless it is empty, and size the size unless it is 0. On an error the
// old font stays.
func (b *bars) setFont(families []string, size float64) error {
	if len(families) == 0 {
		families = b.families()
	}
	if size == 0 {
		size = barSizePt
		if b.font != nil {
			size = b.font.SizePt()
		}
	}
	f, err := bar.LoadFont(families, size, barDPI)
	if err != nil {
		return err
	}
	b.useFont(f)
	return nil
}

// families returns the families the bars' font was loaded from.
func (b *bars) families() []string {
	if b.font == nil || len(b.font.Matches) == 0 {
		return barFonts
	}
	fams := make([]string, len(b.font.Matches))
	for i, m := range b.font.Matches {
		fams[i] = m.Requested
	}
	return fams
}

// barFontReport is what "bar font" prints: the size and the file each
// family resolved to.
func (b *bars) barFontReport() string {
	if b == nil || b.font == nil {
		return "no bar font loaded"
	}
	lines := []string{fmt.Sprintf("size %g", b.font.SizePt())}
	for _, m := range b.font.Matches {
		lines = append(lines, m.String())
	}
	return strings.Join(lines, "\n")
}

// parseBarFont parses the arguments of "bar font": a comma-separated
// list of font families and a size in points, written as in sway's font
// command ("Droid Sans Mono, Noto Sans Mono CJK JP 12", with an optional
// "pango:" in front). Either may be left out: no families keeps the
// families, no size keeps the size.
func parseBarFont(args []string) (families []string, size float64, err error) {
	words := strings.Fields(strings.Join(args, " "))
	if len(words) > 0 {
		words[0] = strings.TrimPrefix(words[0], "pango:")
		if words[0] == "" {
			words = words[1:]
		}
	}
	if n := len(words); n > 0 {
		if v, err := strconv.ParseFloat(words[n-1], 64); err == nil {
			if v < 4 || v > 200 || math.IsNaN(v) {
				return nil, 0, fmt.Errorf("font size %g out of range 4..200", v)
			}
			size = v
			words = words[:n-1]
		}
	}
	for _, fam := range strings.Split(strings.Join(words, " "), ",") {
		if fam = strings.TrimSpace(fam); fam != "" {
			families = append(families, fam)
		}
	}
	if len(families) == 0 && size == 0 {
		return nil, 0, fmt.Errorf("want font families, a size or both")
	}
	return families, size, nil
}

// cmdBarFont is "bar font ARGS".
func cmdBarFont(s *Server, args []string) (string, error) {
	// Without arguments, print what the bars use.
	if len(args) == 0 {
		return s.bar.barFontReport(), nil
	}
	fams, size, err := parseBarFont(args)
	if err != nil {
		return "", err
	}
	if err := s.setBarFont(fams, size); err != nil {
		return "", err
	}
	// Quiet when every font was found, so that the init file does
	// not log on every start; otherwise say what was used instead.
	for _, m := range s.bar.font.Matches {
		if m.Problem() {
			return s.bar.barFontReport(), nil
		}
	}
	return "", nil
}
