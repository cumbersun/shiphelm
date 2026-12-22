package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	ErrOCRUnavailable = errors.New("Context OCR is not available")
	ErrOCRLimit       = errors.New("Context OCR exceeds configured limits")
)

type OCRExtractor interface {
	ImageText(ctx context.Context, path, fileName, mimeType string) (string, error)
	PDFPages(ctx context.Context, path string, pageNumbers []int) ([]ParsedPage, error)
}

type CommandOCROptions struct {
	TesseractPath   string
	PDFToPPMPath    string
	RSVGConvertPath string
	AVIFDecPath     string
	Languages       string
	PageSegMode     int
	MaxPages        int
	DPI             int
	MaxOutputBytes  int64
	TempDir         string
}

type CommandOCR struct {
	tesseractPath   string
	pdfToPPMPath    string
	rsvgConvertPath string
	avifDecPath     string
	languages       string
	pageSegMode     int
	maxPages        int
	dpi             int
	maxOutputBytes  int64
	tempDir         string
}

func NewCommandOCR(opts CommandOCROptions) (*CommandOCR, error) {
	tesseractPath, err := exec.LookPath(strings.TrimSpace(opts.TesseractPath))
	if err != nil {
		return nil, fmt.Errorf("%w: find tesseract: %v", ErrOCRUnavailable, err)
	}
	pdfToPPMPath, err := exec.LookPath(strings.TrimSpace(opts.PDFToPPMPath))
	if err != nil {
		return nil, fmt.Errorf("%w: find pdftoppm: %v", ErrOCRUnavailable, err)
	}
	rsvgConvertPath, err := exec.LookPath(strings.TrimSpace(opts.RSVGConvertPath))
	if err != nil {
		return nil, fmt.Errorf("%w: find rsvg-convert: %v", ErrOCRUnavailable, err)
	}
	avifDecPath, err := exec.LookPath(strings.TrimSpace(opts.AVIFDecPath))
	if err != nil {
		return nil, fmt.Errorf("%w: find avifdec: %v", ErrOCRUnavailable, err)
	}
	if strings.TrimSpace(opts.Languages) == "" {
		return nil, fmt.Errorf("OCR languages are required")
	}
	if opts.PageSegMode < 0 || opts.PageSegMode > 13 {
		return nil, fmt.Errorf("OCR page segmentation mode must be between 0 and 13")
	}
	if opts.MaxPages <= 0 || opts.DPI <= 0 || opts.MaxOutputBytes <= 0 {
		return nil, fmt.Errorf("OCR page, DPI, and output limits must be positive")
	}
	return &CommandOCR{
		tesseractPath: tesseractPath, pdfToPPMPath: pdfToPPMPath,
		rsvgConvertPath: rsvgConvertPath, avifDecPath: avifDecPath,
		languages: strings.TrimSpace(opts.Languages), pageSegMode: opts.PageSegMode,
		maxPages: opts.MaxPages, dpi: opts.DPI, maxOutputBytes: opts.MaxOutputBytes,
		tempDir: strings.TrimSpace(opts.TempDir),
	}, nil
}

func (o *CommandOCR) ImageText(ctx context.Context, path, fileName, mimeType string) (string, error) {
	if o == nil {
		return "", ErrOCRUnavailable
	}
	ocrPath, cleanup, err := o.prepareImage(ctx, path, fileName, mimeType)
	if err != nil {
		return "", err
	}
	if cleanup != nil {
		defer cleanup()
	}
	return o.imageText(ctx, ocrPath, o.maxOutputBytes)
}

const (
	maxNormalizedImagePixels = 40_000_000
	maxNormalizedDimension   = 8192
	maxNormalizedImageBytes  = 100 * 1024 * 1024
)

func (o *CommandOCR) prepareImage(ctx context.Context, path, fileName, mimeType string) (string, func(), error) {
	extension := imageNormalizationExtension(mimeType, fileName, path)
	if extension != ".gif" && extension != ".svg" && extension != ".avif" {
		return path, nil, nil
	}
	dir, err := os.MkdirTemp(o.tempDir, "codrive-context-image-")
	if err != nil {
		return "", nil, fmt.Errorf("create image conversion temporary directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	outputPath := filepath.Join(dir, "image.png")
	switch extension {
	case ".gif":
		if err := convertGIFFirstFrame(path, outputPath); err != nil {
			cleanup()
			return "", nil, err
		}
	case ".svg":
		if err := runImageConverter(ctx, o.rsvgConvertPath, []string{
			"--zoom", "1", "--width", "4096", "--height", "4096", "--keep-aspect-ratio",
			"--background-color=white", "--format=png", "--output", outputPath, path,
		}); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("render Context SVG for OCR: %w", err)
		}
	case ".avif":
		if err := runImageConverter(ctx, o.avifDecPath, []string{
			"--jobs", "1", "--size-limit", strconv.Itoa(maxNormalizedImagePixels),
			"--dimension-limit", strconv.Itoa(maxNormalizedDimension), "--", path, outputPath,
		}); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("decode Context AVIF for OCR: %w", err)
		}
	}
	info, err := os.Stat(outputPath)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("locate normalized Context image: %w", err)
	}
	if info.Size() > maxNormalizedImageBytes {
		cleanup()
		return "", nil, fmt.Errorf("%w: normalized image size=%d limit=%d", ErrOCRLimit, info.Size(), maxNormalizedImageBytes)
	}
	return outputPath, cleanup, nil
}

func imageNormalizationExtension(mimeType, fileName, path string) string {
	switch normalizeMediaType(mimeType) {
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	case "image/avif":
		return ".avif"
	}
	for _, value := range []string{fileName, path} {
		switch extension := strings.ToLower(filepath.Ext(strings.TrimSpace(value))); extension {
		case ".gif", ".svg", ".avif":
			return extension
		}
	}
	return ""
}

func convertGIFFirstFrame(sourcePath, outputPath string) error {
	file, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open Context GIF: %w", err)
	}
	defer file.Close()
	config, err := gif.DecodeConfig(file)
	if err != nil {
		return fmt.Errorf("inspect Context GIF: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > maxNormalizedDimension || config.Height > maxNormalizedDimension ||
		int64(config.Width)*int64(config.Height) > maxNormalizedImagePixels {
		return fmt.Errorf("%w: GIF dimensions=%dx%d", ErrOCRLimit, config.Width, config.Height)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind Context GIF: %w", err)
	}
	frame, err := gif.Decode(file)
	if err != nil {
		return fmt.Errorf("decode Context GIF: %w", err)
	}
	bounds := frame.Bounds()
	canvas := image.NewRGBA(bounds)
	draw.Draw(canvas, bounds, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, bounds, frame, bounds.Min, draw.Over)
	output, err := os.OpenFile(outputPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create normalized Context GIF: %w", err)
	}
	encodeErr := png.Encode(output, canvas)
	closeErr := output.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode normalized Context GIF: %w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close normalized Context GIF: %w", closeErr)
	}
	return nil
}

func runImageConverter(ctx context.Context, commandPath string, args []string) error {
	stderr := &limitedOutput{limit: 16 * 1024}
	command := exec.CommandContext(ctx, commandPath, args...)
	command.Stdout = io.Discard
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (o *CommandOCR) PDFPages(ctx context.Context, path string, pageNumbers []int) ([]ParsedPage, error) {
	if o == nil {
		return nil, ErrOCRUnavailable
	}
	if len(pageNumbers) == 0 || len(pageNumbers) > o.maxPages {
		return nil, fmt.Errorf("%w: requested PDF OCR pages=%d limit=%d", ErrOCRLimit, len(pageNumbers), o.maxPages)
	}
	for index, pageNumber := range pageNumbers {
		if pageNumber <= 0 || (index > 0 && pageNumber <= pageNumbers[index-1]) {
			return nil, fmt.Errorf("PDF OCR page numbers must be positive, unique, and increasing")
		}
	}
	dir, err := os.MkdirTemp(o.tempDir, "codrive-context-ocr-")
	if err != nil {
		return nil, fmt.Errorf("create OCR temporary directory: %w", err)
	}
	defer os.RemoveAll(dir)
	remaining := o.maxOutputBytes
	pages := make([]ParsedPage, 0, len(pageNumbers))
	for _, pageNumber := range pageNumbers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		prefix := filepath.Join(dir, fmt.Sprintf("page-%06d", pageNumber))
		stderr := &limitedOutput{limit: 16 * 1024}
		command := exec.CommandContext(ctx, o.pdfToPPMPath,
			"-f", strconv.Itoa(pageNumber), "-l", strconv.Itoa(pageNumber), "-singlefile",
			"-r", strconv.Itoa(o.dpi), "-png", path, prefix)
		command.Stdout = io.Discard
		command.Stderr = stderr
		if err := command.Run(); err != nil {
			return nil, fmt.Errorf("render PDF page %d for OCR: %w: %s", pageNumber, err, strings.TrimSpace(stderr.String()))
		}
		image := prefix + ".png"
		if _, err := os.Stat(image); err != nil {
			return nil, fmt.Errorf("locate rendered PDF page %d for OCR: %w", pageNumber, err)
		}
		if remaining <= 0 {
			return nil, fmt.Errorf("%w: OCR output exceeds %d bytes", ErrOCRLimit, o.maxOutputBytes)
		}
		text, err := o.imageText(ctx, image, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(text))
		pages = append(pages, ParsedPage{Number: pageNumber, Kind: "page", Text: text})
	}
	return pages, nil
}

func (o *CommandOCR) imageText(ctx context.Context, path string, maxOutputBytes int64) (string, error) {
	stdout := &limitedOutput{limit: maxOutputBytes}
	stderr := &limitedOutput{limit: 16 * 1024}
	command := exec.CommandContext(ctx, o.tesseractPath, path, "stdout", "-l", o.languages, "--psm", strconv.Itoa(o.pageSegMode))
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("run Context OCR: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.exceeded {
		return "", fmt.Errorf("%w: OCR output exceeds %d bytes", ErrOCRLimit, maxOutputBytes)
	}
	return strings.TrimSpace(stdout.String()), nil
}

type limitedOutput struct {
	buffer   bytes.Buffer
	limit    int64
	exceeded bool
}

func (w *limitedOutput) Write(data []byte) (int, error) {
	if w.limit <= 0 {
		w.exceeded = true
		return len(data), nil
	}
	remaining := w.limit - int64(w.buffer.Len())
	if remaining <= 0 {
		w.exceeded = true
		return len(data), nil
	}
	if int64(len(data)) > remaining {
		_, _ = w.buffer.Write(data[:remaining])
		w.exceeded = true
		return len(data), nil
	}
	_, _ = w.buffer.Write(data)
	return len(data), nil
}

func (w *limitedOutput) String() string {
	if w == nil {
		return ""
	}
	return w.buffer.String()
}
