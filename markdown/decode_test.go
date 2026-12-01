package markdown

import (
	"bufio"
	"bytes"
	stdhtml "html"
	"math/rand"
	"testing"

	rendererhtml "github.com/yuin/goldmark/renderer/html"
)

// Decode against the original Goldmark writer path, including arbitrary
// bytes, because its replacement and escaping semantics are not ours to vary.
func TestInlineDecodeMatchesGoldmarkWriter(t *testing.T) {
	decode := func(input []byte) string {
		var out bytes.Buffer
		writer := bufio.NewWriter(&out)
		rendererhtml.DefaultWriter.Write(writer, input)
		_ = writer.Flush()
		return stdhtml.UnescapeString(out.String())
	}
	check := func(input []byte) {
		t.Helper()
		if got, want := decodeInlineText(input), decode(input); got != want {
			t.Fatalf("%x: got %x, want %x", input, got, want)
		}
	}
	for _, input := range []string{
		"", "plain 中文？", "< > \" '", "\x00", "\\&amp;", "&amp;", "&&",
		"&#0;", "&#x1f600;", "&notAnEntity;", "\\* \\& \\！",
	} {
		check([]byte(input))
	}
	rng := rand.New(rand.NewSource(20261111))
	for range 30000 {
		input := make([]byte, rng.Intn(80))
		for i := range input {
			input[i] = byte(rng.Intn(256))
		}
		check(input)
	}
}
