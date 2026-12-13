package parser

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	pdfTextExtractionTimeout = 20 * time.Second
	maxPDFExtractedTextBytes = 256 << 10
)

var (
	ErrPDFTextExtractionUnavailable = errors.New("news: PDF text extractor unavailable")
	ErrPDFTextExtractionFailed      = errors.New("news: PDF text extraction failed")
	ErrPDFTextExtractionEmpty       = errors.New("news: PDF contains no extractable text")
	ErrInvalidPDF                   = errors.New("news: invalid PDF payload")
)

type pdfPrefixBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (w *pdfPrefixBuffer) Write(value []byte) (int, error) {
	if w == nil {
		return 0, io.ErrClosedPipe
	}
	remaining := w.limit - w.buffer.Len()
	if remaining > 0 {
		if len(value) < remaining {
			remaining = len(value)
		}
		_, _ = w.buffer.Write(value[:remaining])
	}
	// Continue draining pdftotext output after retaining the bounded prefix.
	return len(value), nil
}

// ExtractPDFText extracts selectable PDF text through Poppler's pdftotext.
// The caller owns download limits and source authorization; this function only
// accepts bounded bytes and never writes the PDF to disk.
func ExtractPDFText(ctx context.Context, payload []byte) (string, error) {
	if ctx == nil {
		return "", ErrInvalidPDF
	}
	if len(payload) < 8 || !bytes.HasPrefix(payload, []byte("%PDF-")) {
		return "", ErrInvalidPDF
	}
	executable, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", ErrPDFTextExtractionUnavailable
	}

	extractCtx, cancel := context.WithTimeout(ctx, pdfTextExtractionTimeout)
	defer cancel()
	command := exec.CommandContext(extractCtx, executable,
		"-enc", "UTF-8", "-layout", "-nopgbrk", "-", "-",
	)
	command.Stdin = bytes.NewReader(payload)
	output := &pdfPrefixBuffer{limit: maxPDFExtractedTextBytes}
	command.Stdout = output
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(extractCtx.Err(), context.DeadlineExceeded) {
			return "", context.DeadlineExceeded
		}
		return "", ErrPDFTextExtractionFailed
	}

	raw := validPDFUTF8Prefix(output.buffer.String())
	if !utf8.ValidString(raw) {
		return "", ErrPDFTextExtractionFailed
	}
	text := normalizePDFExtractedText(raw)
	if text == "" {
		return "", ErrPDFTextExtractionEmpty
	}
	return text, nil
}


func validPDFUTF8Prefix(value string) string {
	for len(value) > 0 && !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func normalizePDFExtractedText(value string) string {
	lines := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	normalized := make([]string, 0, len(lines))
	for _, line := range lines {
		var builder strings.Builder
		for _, char := range strings.TrimSpace(line) {
			if unicode.IsControl(char) && char != '\t' {
				continue
			}
			builder.WriteRune(char)
		}
		line = strings.Join(strings.Fields(builder.String()), " ")
		if line != "" {
			normalized = append(normalized, line)
		}
	}
	return strings.Join(normalized, "\n")
}
