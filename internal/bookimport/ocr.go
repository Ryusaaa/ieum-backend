package bookimport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var ErrOCRUnavailable = errors.New("ocr engine unavailable")

const defaultOCRLanguage = "kor+eng"

type OCRResult struct {
	Text       string
	Confidence float64
}

type OCRRunner interface {
	RunOCR(ctx context.Context, pdfBytes []byte) (OCRResult, error)
}

type TesseractCLIRunner struct {
	Language string
	Timeout  time.Duration
}

func NewTesseractCLIRunner() *TesseractCLIRunner {
	return &TesseractCLIRunner{
		Language: defaultOCRLanguage,
		Timeout:  2 * time.Minute,
	}
}

func (r *TesseractCLIRunner) RunOCR(ctx context.Context, pdfBytes []byte) (OCRResult, error) {
	tesseractPath, err := exec.LookPath("tesseract")
	if err != nil {
		return OCRResult{}, ErrOCRUnavailable
	}
	pdftoppmPath, err := exec.LookPath("pdftoppm")
	if err != nil {
		return OCRResult{}, ErrOCRUnavailable
	}

	tempDir, err := os.MkdirTemp("", "ieum-ocr-*")
	if err != nil {
		return OCRResult{}, err
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	pdfPath := filepath.Join(tempDir, "input.pdf")
	if err := os.WriteFile(pdfPath, pdfBytes, 0o600); err != nil {
		return OCRResult{}, err
	}

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	imgPrefix := filepath.Join(tempDir, "page")
	renderCmd := exec.CommandContext(runCtx, pdftoppmPath, "-png", pdfPath, imgPrefix)
	if out, err := renderCmd.CombinedOutput(); err != nil {
		return OCRResult{}, fmt.Errorf("pdftoppm failed: %w: %s", err, strings.TrimSpace(string(out)))
	}

	pages, err := filepath.Glob(filepath.Join(tempDir, "page*.png"))
	if err != nil {
		return OCRResult{}, err
	}
	sort.Strings(pages)
	if len(pages) == 0 {
		return OCRResult{}, ErrNoExtractableItems
	}

	lang := strings.TrimSpace(r.Language)
	if lang == "" {
		lang = defaultOCRLanguage
	}

	var combined strings.Builder
	for _, page := range pages {
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		cmd := exec.CommandContext(runCtx, tesseractPath, page, "stdout", "-l", lang)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return OCRResult{}, fmt.Errorf("tesseract failed: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		text := strings.TrimSpace(stdout.String())
		if text != "" {
			if combined.Len() > 0 {
				combined.WriteString("\n\n")
			}
			combined.WriteString(text)
		}
	}

	return OCRResult{
		Text:       combined.String(),
		Confidence: 0.75,
	}, nil
}
