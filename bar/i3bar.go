package bar

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"strconv"
	"strings"
)

// Block is one entry of a status line in the i3bar protocol, as written by
// i3status-rs, i3status and similar programs. Only the fields ntw draws
// are kept. See i3bar-protocol(7).
type Block struct {
	FullText string
	// Color and Background are nil when the block does not set them; the
	// bar's own colors are used then.
	Color      color.Color
	Background color.Color
	// Separator draws a line after the block. SeparatorWidth is the space
	// after the block, line included.
	Separator      bool
	SeparatorWidth int
}

// Defaults of the i3bar protocol and swaybar.
const (
	defaultSeparatorWidth = 9
)

type jsonBlock struct {
	FullText            string `json:"full_text"`
	Color               string `json:"color"`
	Background          string `json:"background"`
	Separator           *bool  `json:"separator"`
	SeparatorBlockWidth *int   `json:"separator_block_width"`
	Markup              string `json:"markup"`
}

// ReadStatus reads a status line program's output and calls update with
// the blocks of every new status line. It returns when r ends or holds
// something it cannot parse.
//
// The output is either the i3bar protocol (a JSON header with "version",
// then an endless JSON array of arrays of blocks) or, as i3status without
// output_format = i3bar writes, one plain text line per status line.
func ReadStatus(r io.Reader, update func([]Block)) error {
	br := bufio.NewReader(r)
	first, err := br.ReadBytes('\n')
	if len(first) == 0 && err != nil {
		return err
	}
	var header struct {
		Version *int `json:"version"`
	}
	if json.Unmarshal(bytes.TrimSpace(first), &header) != nil || header.Version == nil {
		return readPlain(first, br, update)
	}
	return readJSON(br, update)
}

func readPlain(first []byte, br *bufio.Reader, update func([]Block)) error {
	line := first
	for {
		text := strings.TrimRight(string(line), "\r\n")
		update([]Block{{FullText: text, Separator: true, SeparatorWidth: defaultSeparatorWidth}})
		var err error
		line, err = br.ReadBytes('\n')
		if len(line) == 0 && err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// eofReader remembers that its reader ended.
type eofReader struct {
	r   io.Reader
	eof bool
}

func (e *eofReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err == io.EOF {
		e.eof = true
	}
	return n, err
}

func readJSON(br *bufio.Reader, update func([]Block)) error {
	// The array of status lines never closes; the output just stops when
	// the program exits. Decoder.More does not report that end reliably
	// (it can return true at EOF, and Decode then fails with an error that
	// does not wrap io.EOF), so a failure after the end of input counts
	// as the end.
	src := &eofReader{r: br}
	dec := json.NewDecoder(src)
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return fmt.Errorf("i3bar: want [ after the header, got %v", tok)
	}
	for dec.More() {
		var raw []jsonBlock
		if err := dec.Decode(&raw); err != nil {
			if src.eof {
				return nil
			}
			return fmt.Errorf("i3bar: %w", err)
		}
		blocks := make([]Block, 0, len(raw))
		for _, j := range raw {
			blocks = append(blocks, j.block())
		}
		update(blocks)
	}
	return nil
}

func (j jsonBlock) block() Block {
	b := Block{
		FullText:       j.FullText,
		Color:          parseColor(j.Color),
		Background:     parseColor(j.Background),
		Separator:      true,
		SeparatorWidth: defaultSeparatorWidth,
	}
	if j.Markup == "pango" {
		b.FullText = stripMarkup(b.FullText)
	}
	if j.Separator != nil {
		b.Separator = *j.Separator
	}
	if j.SeparatorBlockWidth != nil {
		b.SeparatorWidth = max(*j.SeparatorBlockWidth, 0)
	}
	return b
}

// parseColor parses #RRGGBB or #RRGGBBAA. It returns nil for anything
// else, including "".
func parseColor(s string) color.Color {
	if !strings.HasPrefix(s, "#") || (len(s) != 7 && len(s) != 9) {
		return nil
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return nil
	}
	if len(s) == 7 {
		v = v<<8 | 0xff
	}
	// color.NRGBA: the alpha is not premultiplied, as in the protocol.
	return color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

// stripMarkup turns Pango markup into plain text: it drops the tags and
// decodes the five XML entities. ntw draws the text in one style, so the
// fonts, weights and colors of <span> are lost.
func stripMarkup(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>' && inTag:
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`,
		"&apos;", "'", "&amp;", "&").Replace(b.String())
}
