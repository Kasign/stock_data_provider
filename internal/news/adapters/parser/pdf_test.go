package parser

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"
)

func minimalTextPDF(text string) []byte {
	stream := fmt.Sprintf("BT /F1 12 Tf 72 220 Td (%s) Tj ET", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
	}
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = output.Len()
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n", len(offsets))
	output.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xrefOffset)
	return output.Bytes()
}

func TestExtractPDFTextRejectsNonPDFPayload(t *testing.T) {
	if _, err := ExtractPDFText(context.Background(), []byte("not a PDF")); err != ErrInvalidPDF {
		t.Fatalf("error = %v, want ErrInvalidPDF", err)
	}
}

func TestExtractPDFTextUsesBoundedPopplerExtraction(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext is not installed")
	}
	got, err := ExtractPDFText(context.Background(), minimalTextPDF("CNINFO PDF BODY"))
	if err != nil {
		t.Fatalf("ExtractPDFText() error = %v", err)
	}
	if !strings.Contains(got, "CNINFO PDF BODY") {
		t.Fatalf("extracted text = %q", got)
	}
}

func TestNormalizePDFExtractedTextPreservesParagraphs(t *testing.T) {
	got := normalizePDFExtractedText("  第一段   内容  \r\n\r\n 第二段\t内容 ")
	if got != "第一段 内容\n第二段 内容" {
		t.Fatalf("normalized text = %q", got)
	}
}

func TestValidPDFUTF8PrefixTrimsIncompleteTrailingRune(t *testing.T) {
	got := validPDFUTF8Prefix("公告正文中")
	if got != "公告正文中" {
		t.Fatalf("valid prefix = %q", got)
	}
	got = validPDFUTF8Prefix("公告正文中"[:len("公告正文中")-1])
	if !utf8.ValidString(got) || got != "公告正文" {
		t.Fatalf("trimmed prefix = %q", got)
	}
}
