package api

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func buildPDFBody(t *testing.T, text string) string {
	t.Helper()
	content := "BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET"
	var buffer bytes.Buffer
	writer := zlib.NewWriter(&buffer)
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>\nendobj\n" +
		"4 0 obj\n<< /Length " + fmt.Sprint(buffer.Len()) + " >>\nstream\n" +
		buffer.String() + "\nendstream\nendobj\n%%EOF\n"
}

func TestPDFUploadExtractsTextAndRefusesBrokenFiles(t *testing.T) {
	f := setup(t, runtime.Mock{})
	_, conversation := f.conversation(t)

	upload := func(name, mediaType, content string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/conversations/"+conversation.ID+"/attachments", strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+testToken)
		req.Header.Set("Content-Type", mediaType)
		req.Header.Set("X-GroupBot-Filename", name)
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data
	}

	status, body := upload("report.pdf", "application/pdf", buildPDFBody(t, "Extracted revenue"))
	if status != 201 {
		t.Fatalf("pdf upload: %d %s", status, body)
	}
	item := decodeInto[storage.Attachment](t, body)
	if !item.TextExtracted {
		t.Fatalf("pdf text not extracted: %+v", item)
	}

	// An encrypted PDF fails closed with a clear 400 rather than being stored.
	encrypted := buildPDFBody(t, "secret") + "/Encrypt 9 0 R\n"
	if status, _ = upload("locked.pdf", "application/pdf", encrypted); status != 400 {
		t.Fatalf("encrypted pdf accepted: %d", status)
	}
	// A file that is not a PDF at all is refused, not stored as a document.
	if status, _ = upload("fake.pdf", "application/pdf", "not a pdf"); status != 400 {
		t.Fatalf("non-pdf accepted: %d", status)
	}
	// A PDF with no text layer is accepted, and the prompt says it is a scan
	// instead of implying it was read.
	scan := "%PDF-1.4\n1 0 obj\n<< /Type /Page >>\nendobj\n%%EOF\n"
	status, body = upload("scan.pdf", "application/pdf", scan)
	if status != 201 {
		t.Fatalf("scan upload: %d %s", status, body)
	}
	scanned := decodeInto[storage.Attachment](t, body)
	if scanned.TextExtracted {
		t.Fatal("scanned pdf claimed text")
	}
	prompt := storage.AttachmentPrompt([]storage.AttachmentContext{{Filename: "scan.pdf", MediaType: "application/pdf"}})
	if !strings.Contains(prompt, "no extractable text layer") {
		t.Fatalf("scan prompt: %s", prompt)
	}
}
