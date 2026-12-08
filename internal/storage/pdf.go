package storage

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// PDF extraction limits. A PDF is the one attachment type that needs real
// parsing, so both the work and the output are bounded: page count bounds the
// walk, and the text cap matches the other attachments.
const (
	MaxPDFPages     = 200
	MaxPDFTextBytes = MaxAttachmentText
)

// ErrUnsupportedPDF is returned for a PDF this extractor refuses to handle. It
// is distinct from "no text found": an encrypted or malformed file must fail
// closed rather than be stored as if it were a scanned document.
var ErrUnsupportedPDF = errors.New("pdf cannot be extracted")

// ExtractPDFText pulls text out of a text-based PDF.
//
// The scope is deliberately narrow and stated in the docs: literal strings shown
// by Tj/TJ/'/" operators inside BT/ET blocks. Hex strings and CID-keyed fonts
// need the embedded CMap to decode, and guessing there produces plausible-
// looking garbage, so they are skipped rather than guessed. A scanned PDF has no
// text operators at all and yields empty text with no error, which the prompt
// path reports honestly instead of pretending the file was read.
func ExtractPDFText(body []byte) (string, error) {
	if len(body) < 8 || !bytes.HasPrefix(body, []byte("%PDF-")) {
		return "", ErrUnsupportedPDF
	}
	// An encrypted PDF cannot be read without the password, and silently storing
	// it would let the model claim to have read a document it never saw.
	if bytes.Contains(body, []byte("/Encrypt")) {
		return "", ErrUnsupportedPDF
	}
	// A file that never reaches its end is truncated, not a scan. Treating it as
	// "no text" would hide a corrupt upload behind a plausible label.
	if !bytes.Contains(body, []byte("%%EOF")) {
		return "", ErrUnsupportedPDF
	}
	if countPDFPages(body) > MaxPDFPages {
		return "", ErrUnsupportedPDF
	}

	var out strings.Builder
	for _, stream := range pdfStreams(body) {
		if out.Len() >= MaxPDFTextBytes {
			break
		}
		decoded := stream
		// Flate is by far the common case. A stream that does not inflate is
		// treated as raw, which is what an uncompressed content stream is.
		if inflated, err := inflatePDFStream(stream); err == nil {
			decoded = inflated
		}
		writePDFText(&out, decoded)
	}
	text := strings.TrimSpace(out.String())
	if len(text) > MaxPDFTextBytes {
		text = text[:MaxPDFTextBytes]
	}
	// A NUL or a high ratio of replacement characters means the font encoding was
	// not understood; reporting nothing is better than reporting mojibake.
	if strings.IndexByte(text, 0) >= 0 || !utf8.ValidString(text) {
		return "", ErrUnsupportedPDF
	}
	return text, nil
}

// countPDFPages counts page objects. It over-counts for incremental updates, so
// the limit is a bound on work, not an exact page number.
func countPDFPages(body []byte) int {
	pages, from := 0, 0
	for {
		i := bytes.Index(body[from:], []byte("/Type"))
		if i < 0 {
			return pages
		}
		at := from + i + len("/Type")
		// The value follows optional whitespace, so "/Type /Page" is the same as
		// "/Type/Page".
		for at < len(body) && (body[at] == ' ' || body[at] == '\n' || body[at] == '\r' || body[at] == '\t') {
			at++
		}
		// /Pages is the tree node, /Page is a leaf.
		if bytes.HasPrefix(body[at:], []byte("/Page")) && !bytes.HasPrefix(body[at:], []byte("/Pages")) {
			pages++
		}
		from = at
	}
}

// pdfStreams returns the raw bytes of every stream block.
func pdfStreams(body []byte) [][]byte {
	var streams [][]byte
	from := 0
	for {
		i := bytes.Index(body[from:], []byte("stream"))
		if i < 0 {
			return streams
		}
		start := from + i + len("stream")
		// The keyword is followed by CRLF or LF, not by an arbitrary byte.
		if start < len(body) && body[start] == '\r' {
			start++
		}
		if start < len(body) && body[start] == '\n' {
			start++
		}
		end := bytes.Index(body[start:], []byte("endstream"))
		if end < 0 {
			return streams
		}
		streams = append(streams, body[start:start+end])
		from = start + end + len("endstream")
	}
}

func inflatePDFStream(stream []byte) ([]byte, error) {
	reader, err := zlib.NewReader(bytes.NewReader(bytes.TrimSpace(stream)))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	// Bound the inflate: a small compressed stream can expand enormously.
	decoded, err := io.ReadAll(io.LimitReader(reader, MaxPDFTextBytes*8))
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

// writePDFText walks a content stream and appends the text it shows.
func writePDFText(out *strings.Builder, stream []byte) {
	inText := false
	for i := 0; i < len(stream); i++ {
		switch {
		case bytes.HasPrefix(stream[i:], []byte("BT")):
			inText = true
			i++
		case bytes.HasPrefix(stream[i:], []byte("ET")):
			inText = false
			i++
			out.WriteByte('\n')
		case stream[i] == '(' && inText:
			text, next := readPDFString(stream, i)
			out.WriteString(text)
			i = next
		case stream[i] == '<' && inText && i+1 < len(stream) && stream[i+1] == '<':
			// A dictionary inside a content stream, not a string.
			i++
		case bytes.HasPrefix(stream[i:], []byte("TJ")), bytes.HasPrefix(stream[i:], []byte("Tj")):
			i++
		case bytes.HasPrefix(stream[i:], []byte("Td")), bytes.HasPrefix(stream[i:], []byte("TD")), bytes.HasPrefix(stream[i:], []byte("T*")):
			i++
			out.WriteByte('\n')
		}
	}
}

// readPDFString reads one literal string starting at the opening paren and
// returns its decoded text plus the index of the closing paren.
func readPDFString(stream []byte, start int) (string, int) {
	var b strings.Builder
	depth := 0
	for i := start; i < len(stream); i++ {
		switch stream[i] {
		case '\\':
			if i+1 >= len(stream) {
				return b.String(), i
			}
			i++
			switch stream[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case '\n':
				// A backslash-newline is a continuation and produces nothing.
			case '(', ')', '\\':
				b.WriteByte(stream[i])
			default:
				// An octal escape is up to three digits.
				if stream[i] >= '0' && stream[i] <= '7' {
					digits := []byte{stream[i]}
					for len(digits) < 3 && i+1 < len(stream) && stream[i+1] >= '0' && stream[i+1] <= '7' {
						i++
						digits = append(digits, stream[i])
					}
					if value, err := strconv.ParseUint(string(digits), 8, 8); err == nil {
						b.WriteByte(byte(value))
					}
				}
			}
		case '(':
			depth++
			if depth > 1 {
				b.WriteByte('(')
			}
		case ')':
			depth--
			if depth == 0 {
				return b.String(), i
			}
			b.WriteByte(')')
		default:
			b.WriteByte(stream[i])
		}
	}
	return b.String(), len(stream) - 1
}

// extractPDFFile is the upload-time entry point. Extraction happens once, here,
// so no parsing runs while a Run holds a slot.
func extractPDFFile(path string) (string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return ExtractPDFText(body)
}
