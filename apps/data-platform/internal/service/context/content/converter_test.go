package content

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandOfficeConverterUsesIsolatedProfileAndCleansOutput(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.WriteFile(source, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	convertedFixture := filepath.Join(dir, "fixture.docx")
	writeTestDOCX(t, convertedFixture, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>转换结果</w:t></w:r></w:p></w:body></w:document>`)
	argsPath := filepath.Join(dir, "args.txt")
	commandPath := writeExecutable(t, dir, "soffice-stub", `#!/bin/sh
printf '%s\n' "$@" > "$STUB_ARGS_PATH"
out=''
source=''
previous=''
for argument in "$@"; do
  if [ "$previous" = '--outdir' ]; then out="$argument"; fi
  previous="$argument"
  source="$argument"
done
base="$(basename "$source" .doc)"
cp "$STUB_OFFICE_FIXTURE" "$out/$base.docx"
`)
	t.Setenv("STUB_ARGS_PATH", argsPath)
	t.Setenv("STUB_OFFICE_FIXTURE", convertedFixture)
	converter := NewCommandOfficeConverter(CommandOfficeOptions{LibreOfficePath: commandPath, TempDir: dir})
	converted, err := converter.Convert(context.Background(), source, formatDOC, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(converted.Path) != ".docx" {
		t.Fatalf("converted path = %q", converted.Path)
	}
	data, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	args := string(data)
	if !strings.Contains(args, "--headless") || !strings.Contains(args, "UserInstallation=file://") ||
		!strings.Contains(args, "--convert-to") || !strings.Contains(args, "/input/source.doc") {
		t.Fatalf("LibreOffice args = %q", args)
	}
	outputDir := filepath.Dir(converted.Path)
	converted.Cleanup()
	if _, err := os.Stat(outputDir); !os.IsNotExist(err) {
		t.Fatalf("converted output dir still exists: %v", err)
	}
}

func TestCommandOfficeConverterRejectsExpandedOutputOverLimit(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "legacy.doc")
	if err := os.WriteFile(source, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(dir, "oversized.docx")
	if err := os.WriteFile(fixture, make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	commandPath := writeExecutable(t, dir, "soffice-stub", `#!/bin/sh
out=''
source=''
previous=''
for argument in "$@"; do
  if [ "$previous" = '--outdir' ]; then out="$argument"; fi
  previous="$argument"
  source="$argument"
done
base="$(basename "$source" .doc)"
cp "$STUB_OFFICE_FIXTURE" "$out/$base.docx"
`)
	t.Setenv("STUB_OFFICE_FIXTURE", fixture)
	converter := NewCommandOfficeConverter(CommandOfficeOptions{LibreOfficePath: commandPath, TempDir: dir})
	_, err := converter.Convert(context.Background(), source, formatDOC, 1024)
	if err == nil || !strings.Contains(err.Error(), ErrFileTooLarge.Error()) {
		t.Fatalf("Convert() error = %v", err)
	}
}

func TestCommandOCRNormalizesGIFSVGAndAVIFBeforeTesseract(t *testing.T) {
	dir := t.TempDir()
	ocrInputPath := filepath.Join(dir, "ocr-input.txt")
	tesseractPath := writeExecutable(t, dir, "tesseract-stub", `#!/bin/sh
printf '%s' "$1" > "$STUB_OCR_INPUT_PATH"
printf '图中退款方案'
`)
	pdfToPPMPath := writeExecutable(t, dir, "pdftoppm-stub", "#!/bin/sh\nexit 0\n")
	rsvgPath := writeExecutable(t, dir, "rsvg-convert-stub", `#!/bin/sh
output=''
previous=''
for argument in "$@"; do
  if [ "$previous" = '--output' ]; then output="$argument"; fi
  previous="$argument"
done
printf '\211PNG\r\n\032\n' > "$output"
`)
	avifPath := writeExecutable(t, dir, "avifdec-stub", `#!/bin/sh
for argument in "$@"; do output="$argument"; done
printf '\211PNG\r\n\032\n' > "$output"
`)
	t.Setenv("STUB_OCR_INPUT_PATH", ocrInputPath)
	ocr, err := NewCommandOCR(CommandOCROptions{
		TesseractPath: tesseractPath, PDFToPPMPath: pdfToPPMPath,
		RSVGConvertPath: rsvgPath, AVIFDecPath: avifPath,
		Languages: "chi_sim+eng", PageSegMode: 6, MaxPages: 10, DPI: 200,
		MaxOutputBytes: 1024, TempDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}

	gifPath := filepath.Join(dir, "diagram.gif")
	gifFile, err := os.OpenFile(gifPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	palette := color.Palette{color.White, color.Black}
	imageData := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
	if err := gif.Encode(gifFile, imageData, nil); err != nil {
		t.Fatal(err)
	}
	if err := gifFile.Close(); err != nil {
		t.Fatal(err)
	}
	svgPath := filepath.Join(dir, "diagram.svg")
	if err := os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><text>退款</text></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	avifInputPath := filepath.Join(dir, "diagram.avif")
	if err := os.WriteFile(avifInputPath, []byte("avif"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{gifPath, svgPath, avifInputPath} {
		text, err := ocr.ImageText(context.Background(), path, filepath.Base(path), "")
		if err != nil {
			t.Fatalf("ImageText(%q) error = %v", path, err)
		}
		if text != "图中退款方案" {
			t.Fatalf("ImageText(%q) = %q", path, text)
		}
		convertedPath, err := os.ReadFile(ocrInputPath)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Ext(string(convertedPath)) != ".png" {
			t.Fatalf("OCR input for %q = %q", path, convertedPath)
		}
	}
}

func TestCommandOCRUsesOriginalFileNameForExtensionlessTemporaryPath(t *testing.T) {
	dir := t.TempDir()
	ocrInputPath := filepath.Join(dir, "ocr-input.txt")
	tesseractPath := writeExecutable(t, dir, "tesseract-stub", `#!/bin/sh
printf '%s' "$1" > "$STUB_OCR_INPUT_PATH"
printf '图中退款方案'
`)
	pdfToPPMPath := writeExecutable(t, dir, "pdftoppm-stub", "#!/bin/sh\nexit 0\n")
	rsvgPath := writeExecutable(t, dir, "rsvg-convert-stub", `#!/bin/sh
output=''
previous=''
for argument in "$@"; do
  if [ "$previous" = '--output' ]; then output="$argument"; fi
  previous="$argument"
done
printf '\211PNG\r\n\032\n' > "$output"
`)
	avifPath := writeExecutable(t, dir, "avifdec-stub", "#!/bin/sh\nexit 0\n")
	t.Setenv("STUB_OCR_INPUT_PATH", ocrInputPath)
	ocr, err := NewCommandOCR(CommandOCROptions{
		TesseractPath: tesseractPath, PDFToPPMPath: pdfToPPMPath,
		RSVGConvertPath: rsvgPath, AVIFDecPath: avifPath,
		Languages: "chi_sim+eng", PageSegMode: 6, MaxPages: 10, DPI: 200,
		MaxOutputBytes: 1024, TempDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	temporaryPath := filepath.Join(dir, "source")
	if err := os.WriteFile(temporaryPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>退款</text></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ocr.ImageText(context.Background(), temporaryPath, "diagram.svg", "image/svg+xml"); err != nil {
		t.Fatal(err)
	}
	convertedPath, err := os.ReadFile(ocrInputPath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(string(convertedPath)) != ".png" {
		t.Fatalf("OCR input = %q", convertedPath)
	}
}

func TestCommandOCRUsesMIMETypeWhenBusinessFileNameHasNoExtension(t *testing.T) {
	dir := t.TempDir()
	ocrInputPath := filepath.Join(dir, "ocr-input.txt")
	tesseractPath := writeExecutable(t, dir, "tesseract-stub", `#!/bin/sh
printf '%s' "$1" > "$STUB_OCR_INPUT_PATH"
printf '图中退款方案'
`)
	pdfToPPMPath := writeExecutable(t, dir, "pdftoppm-stub", "#!/bin/sh\nexit 0\n")
	rsvgPath := writeExecutable(t, dir, "rsvg-convert-stub", `#!/bin/sh
printf '%s\n' "$@" > "$STUB_RSVG_ARGS_PATH"
output=''
previous=''
for argument in "$@"; do
  if [ "$previous" = '--output' ]; then output="$argument"; fi
  previous="$argument"
done
printf '\211PNG\r\n\032\n' > "$output"
`)
	avifPath := writeExecutable(t, dir, "avifdec-stub", `#!/bin/sh
for argument in "$@"; do output="$argument"; done
printf '\211PNG\r\n\032\n' > "$output"
`)
	t.Setenv("STUB_OCR_INPUT_PATH", ocrInputPath)
	rsvgArgsPath := filepath.Join(dir, "rsvg-args.txt")
	t.Setenv("STUB_RSVG_ARGS_PATH", rsvgArgsPath)
	ocr, err := NewCommandOCR(CommandOCROptions{
		TesseractPath: tesseractPath, PDFToPPMPath: pdfToPPMPath,
		RSVGConvertPath: rsvgPath, AVIFDecPath: avifPath,
		Languages: "chi_sim+eng", PageSegMode: 6, MaxPages: 10, DPI: 200,
		MaxOutputBytes: 1024, TempDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		mimeType string
		write    func(string)
	}{
		{
			name: "gif", mimeType: "image/gif",
			write: func(path string) {
				file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				imageData := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.White, color.Black})
				if err := gif.Encode(file, imageData, nil); err != nil {
					t.Fatal(err)
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "svg", mimeType: "image/svg+xml",
			write: func(path string) {
				if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>退款</text></svg>`), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "avif", mimeType: "image/avif",
			write: func(path string) {
				if err := os.WriteFile(path, []byte("avif"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sourcePath := filepath.Join(t.TempDir(), "source")
			test.write(sourcePath)
			if _, err := ocr.ImageText(context.Background(), sourcePath, "需求附件", test.mimeType); err != nil {
				t.Fatal(err)
			}
			convertedPath, err := os.ReadFile(ocrInputPath)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Ext(string(convertedPath)) != ".png" {
				t.Fatalf("OCR input for MIME %q = %q", test.mimeType, convertedPath)
			}
		})
	}

	rsvgArgs, err := os.ReadFile(rsvgArgsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rsvgArgs), "--zoom\n1\n") {
		t.Fatalf("rsvg-convert args = %q", rsvgArgs)
	}
}

func writeExecutable(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}
