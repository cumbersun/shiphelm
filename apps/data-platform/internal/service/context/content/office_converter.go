package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

var ErrOfficeUnavailable = errors.New("Context legacy Office converter is not available")

type ConvertedOfficeFile struct {
	Path    string
	Cleanup func()
}

type OfficeConverter interface {
	Convert(ctx context.Context, sourcePath string, format fileFormat, maxBytes int64) (ConvertedOfficeFile, error)
}

type CommandOfficeOptions struct {
	LibreOfficePath string
	TempDir         string
}

type CommandOfficeConverter struct {
	libreOfficePath string
	tempDir         string
}

func NewCommandOfficeConverter(opts CommandOfficeOptions) *CommandOfficeConverter {
	return &CommandOfficeConverter{
		libreOfficePath: strings.TrimSpace(opts.LibreOfficePath),
		tempDir:         strings.TrimSpace(opts.TempDir),
	}
}

func (c *CommandOfficeConverter) Convert(ctx context.Context, sourcePath string, format fileFormat, maxBytes int64) (ConvertedOfficeFile, error) {
	if c == nil || c.libreOfficePath == "" {
		return ConvertedOfficeFile{}, ErrOfficeUnavailable
	}
	commandPath, err := exec.LookPath(c.libreOfficePath)
	if err != nil {
		return ConvertedOfficeFile{}, fmt.Errorf("%w: find LibreOffice: %v", ErrOfficeUnavailable, err)
	}
	targetExtension, err := convertedOfficeExtension(format)
	if err != nil {
		return ConvertedOfficeFile{}, err
	}
	sourceExtension, err := legacyOfficeExtension(format)
	if err != nil {
		return ConvertedOfficeFile{}, err
	}
	if maxBytes <= 0 {
		return ConvertedOfficeFile{}, fmt.Errorf("legacy Office conversion size limit must be positive")
	}
	tempDir, err := os.MkdirTemp(c.tempDir, "codrive-context-office-")
	if err != nil {
		return ConvertedOfficeFile{}, fmt.Errorf("create legacy Office temporary directory: %w", err)
	}
	removeTempDir := func() { _ = os.RemoveAll(tempDir) }
	profileDir := filepath.Join(tempDir, "profile")
	inputDir := filepath.Join(tempDir, "input")
	outputDir := filepath.Join(tempDir, "output")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		removeTempDir()
		return ConvertedOfficeFile{}, fmt.Errorf("create LibreOffice profile directory: %w", err)
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		removeTempDir()
		return ConvertedOfficeFile{}, fmt.Errorf("create LibreOffice output directory: %w", err)
	}
	if err := os.MkdirAll(inputDir, 0o700); err != nil {
		removeTempDir()
		return ConvertedOfficeFile{}, fmt.Errorf("create LibreOffice input directory: %w", err)
	}
	stagedSourcePath := filepath.Join(inputDir, "source."+sourceExtension)
	if err := copyLegacyOfficeSource(sourcePath, stagedSourcePath, maxBytes); err != nil {
		removeTempDir()
		return ConvertedOfficeFile{}, err
	}
	profileURL := (&url.URL{Scheme: "file", Path: profileDir}).String()
	stderr := &limitedOutput{limit: 16 * 1024}
	command := exec.CommandContext(ctx, commandPath,
		"--headless", "--nologo", "--nodefault", "--nolockcheck", "--norestore",
		"-env:UserInstallation="+profileURL,
		"--convert-to", targetExtension, "--outdir", outputDir, stagedSourcePath,
	)
	command.Stdout = io.Discard
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		removeTempDir()
		return ConvertedOfficeFile{}, fmt.Errorf("convert legacy Office file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	baseName := strings.TrimSuffix(filepath.Base(stagedSourcePath), filepath.Ext(stagedSourcePath)) + "." + targetExtension
	convertedPath := filepath.Join(outputDir, baseName)
	info, err := os.Stat(convertedPath)
	if err != nil {
		removeTempDir()
		return ConvertedOfficeFile{}, fmt.Errorf("locate converted legacy Office file: %w", err)
	}
	if info.Size() > maxBytes {
		removeTempDir()
		return ConvertedOfficeFile{}, fmt.Errorf("%w: converted Office size=%d limit=%d", ErrFileTooLarge, info.Size(), maxBytes)
	}
	var cleanupOnce sync.Once
	return ConvertedOfficeFile{
		Path: convertedPath,
		Cleanup: func() {
			cleanupOnce.Do(removeTempDir)
		},
	}, nil
}

func copyLegacyOfficeSource(sourcePath, targetPath string, maxBytes int64) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open legacy Office source: %w", err)
	}
	defer source.Close()
	target, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create staged legacy Office source: %w", err)
	}
	written, copyErr := io.Copy(target, io.LimitReader(source, maxBytes+1))
	closeErr := target.Close()
	if copyErr != nil {
		return fmt.Errorf("stage legacy Office source: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged legacy Office source: %w", closeErr)
	}
	if written > maxBytes {
		return fmt.Errorf("%w: staged Office size=%d limit=%d", ErrFileTooLarge, written, maxBytes)
	}
	return nil
}

func convertedOfficeExtension(format fileFormat) (string, error) {
	switch format {
	case formatDOC:
		return "docx", nil
	case formatXLS:
		return "xlsx", nil
	case formatPPT:
		return "pptx", nil
	default:
		return "", fmt.Errorf("unsupported legacy Office conversion format %d", format)
	}
}

func legacyOfficeExtension(format fileFormat) (string, error) {
	switch format {
	case formatDOC:
		return "doc", nil
	case formatXLS:
		return "xls", nil
	case formatPPT:
		return "ppt", nil
	default:
		return "", fmt.Errorf("unsupported legacy Office source format %d", format)
	}
}
