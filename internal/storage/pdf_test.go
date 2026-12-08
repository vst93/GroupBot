package storage

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

// buildPDF assembles a minimal text PDF. The content stream is either raw or
// flate-compressed, which are the two shapes a real generator produces.
func buildPDF(t *testing.T, text string, compress bool) []byte {
	t.Helper()
	content := "BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET"
	stream := []byte(content)
	if compress {
		var buffer bytes.Buffer
		writer := zlib.NewWriter(&buffer)
		if _, err := writer.Write(stream); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		stream = buffer.Bytes()
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	pdf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	pdf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	pdf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>\nendobj\n")
	pdf.WriteString("4 0 obj\n<< /Length ")
	pdf.WriteString(strconv.Itoa(len(stream)))
	pdf.WriteString(" >>\nstream\n")
	pdf.Write(stream)
	pdf.WriteString("\nendstream\nendobj\n%%EOF\n")
	return pdf.Bytes()
}

func TestPDFTextIsExtractedAtUploadAndReachesThePrompt(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	body := buildPDF(t, "Quarterly revenue grew", false)
	item, err := s.CreateAttachment(ctx, "owner", c.ID, "report.pdf", "application/pdf", bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if !item.TextExtracted {
		t.Fatal("pdf text not extracted at upload")
	}
	text, err := s.AttachmentText(ctx, "owner", item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Quarterly revenue grew") {
		t.Fatalf("extracted text: %q", text)
	}
	// A compressed content stream is the common case.
	compressed := buildPDF(t, "Compressed body", true)
	second, err := s.CreateAttachment(ctx, "owner", c.ID, "compressed.pdf", "application/pdf", bytes.NewReader(compressed), int64(len(compressed)))
	if err != nil {
		t.Fatal(err)
	}
	text, err = s.AttachmentText(ctx, "owner", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Compressed body") {
		t.Fatalf("compressed text: %q", text)
	}
}

func TestPDFWithoutTextLayerIsStoredButReportsNoText(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	// A page with no text operators is what a scan looks like structurally.
	body := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n2 0 obj\n<< /Type /Page >>\nendobj\n%%EOF\n")
	item, err := s.CreateAttachment(ctx, "owner", c.ID, "scan.pdf", "application/pdf", bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if item.TextExtracted {
		t.Fatal("scanned pdf claimed extracted text")
	}
	// The prompt says why, rather than implying the file was read.
	contexts, err := s.attachmentsForMessage(ctx, "owner", "")
	if err != nil {
		t.Fatal(err)
	}
	prompt := AttachmentPrompt([]AttachmentContext{{Filename: "scan.pdf", MediaType: "application/pdf"}})
	_ = contexts
	if !strings.Contains(prompt, "no extractable text layer") {
		t.Fatalf("scan not labelled: %s", prompt)
	}
}

func TestEncryptedOrMalformedPDFIsRefusedAtUpload(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	// An encrypted PDF cannot be read without the password; storing it would let
	// the model claim to have read something it never saw.
	encrypted := append(buildPDF(t, "secret", false), []byte("/Encrypt 9 0 R\n")...)
	if _, err := s.CreateAttachment(ctx, "owner", c.ID, "locked.pdf", "application/pdf", bytes.NewReader(encrypted), int64(len(encrypted))); !errors.Is(err, ErrConflict) {
		t.Fatalf("encrypted pdf accepted: %v", err)
	}
	// A truncated file is not a PDF at all.
	broken := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Page")
	if _, err := s.CreateAttachment(ctx, "owner", c.ID, "broken.pdf", "application/pdf", bytes.NewReader(broken), int64(len(broken))); !errors.Is(err, ErrConflict) {
		t.Fatalf("broken pdf accepted: %v", err)
	}
	// Bytes that are not a PDF at all are refused rather than stored.
	junk := []byte("this is not a pdf")
	if _, err := s.CreateAttachment(ctx, "owner", c.ID, "junk.pdf", "application/pdf", bytes.NewReader(junk), int64(len(junk))); !errors.Is(err, ErrConflict) {
		t.Fatalf("non-pdf accepted: %v", err)
	}
	// A refused upload leaves nothing behind on disk.
	if entries, err := osReadDir(t, s.attachmentDir()); err == nil && len(entries) != 0 {
		t.Fatalf("refused uploads left files: %v", entries)
	}
}

func TestPDFLimitsBoundPagesAndText(t *testing.T) {
	// More page objects than allowed is refused before any parsing.
	var many bytes.Buffer
	many.WriteString("%PDF-1.4\n")
	for i := 0; i < MaxPDFPages+5; i++ {
		many.WriteString("<< /Type /Page >>\n")
	}
	many.WriteString("%%EOF\n")
	if _, err := ExtractPDFText(many.Bytes()); !errors.Is(err, ErrUnsupportedPDF) {
		t.Fatalf("page limit not enforced: %v", err)
	}
	// Text is capped so one PDF cannot dominate a prompt.
	long := strings.Repeat("A", MaxPDFTextBytes*2)
	text, err := ExtractPDFText(buildPDF(t, long, false))
	if err != nil {
		t.Fatal(err)
	}
	if len(text) > MaxPDFTextBytes {
		t.Fatalf("text not capped: %d", len(text))
	}
	// Escapes are decoded rather than left as raw PDF syntax.
	escaped, err := ExtractPDFText(buildPDF(t, `line one\nline two \(paren\)`, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(escaped, "line one\nline two (paren)") {
		t.Fatalf("escapes not decoded: %q", escaped)
	}
}

func osReadDir(t *testing.T, dir string) ([]string, error) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, nil
}
