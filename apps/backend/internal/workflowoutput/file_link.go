package workflowoutput

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"
)

// FileConfig and LinkConfig describe expected deliverables. Naming and address
// rules are plain instructions; validation never evaluates them as templates or
// regular expressions and never reads file contents or remote URLs.
type FileConfig struct {
	Format       *string `json:"format,omitempty"`
	FileNameRule string  `json:"fileNameRule,omitempty"`
}

type LinkConfig struct {
	Purpose     string `json:"purpose,omitempty"`
	AddressRule string `json:"addressRule,omitempty"`
}

// FileReference identifies a single platform file. A valid shape does not prove
// that the file exists or grant permission to read it.
type FileReference struct {
	FileID string `json:"fileId"`
	Name   string `json:"name"`
}

// ConfigurationDecodeError lets callers identify malformed new configuration
// fields without changing the handling of other persisted graph errors.
type ConfigurationDecodeError struct {
	Field string
	Cause error
}

func (err *ConfigurationDecodeError) Error() string {
	return fmt.Sprintf("invalid %s: %v", err.Field, err.Cause)
}

func (err *ConfigurationDecodeError) Unwrap() error { return err.Cause }

func fileFormatOf(row Declaration) string {
	if row.FileConfig == nil || row.FileConfig.Format == nil {
		return "ANY"
	}
	return *row.FileConfig.Format
}

func validateFileLinkConfig(row Declaration) error {
	if row.FileConfig != nil {
		if row.Type != "FILE" {
			return fmt.Errorf("only FILE output may configure fileConfig")
		}
		switch fileFormatOf(row) {
		case "ANY", "PDF", "DOCX", "XLSX", "PPTX", "CSV", "IMAGE", "AUDIO", "VIDEO", "ZIP":
		default:
			return fmt.Errorf("unsupported file format")
		}
		if utf8.RuneCountInString(row.FileConfig.FileNameRule) > 200 {
			return fmt.Errorf("fileNameRule exceeds 200 characters")
		}
	}
	if row.LinkConfig != nil {
		if row.Type != "LINK" {
			return fmt.Errorf("only LINK output may configure linkConfig")
		}
		if utf8.RuneCountInString(row.LinkConfig.Purpose) > 200 || utf8.RuneCountInString(row.LinkConfig.AddressRule) > 1000 {
			return fmt.Errorf("link purpose exceeds 200 characters or addressRule exceeds 1000 characters")
		}
	}
	return nil
}

func validateFileLinkResult(declaration Declaration, result Result) error {
	if result.Type == "FILE" && result.Materials != nil {
		if result.Content != nil || len(result.Data) > 0 || result.File != nil || result.URL != nil || len(result.Materials) == 0 || len(result.Materials) > 64 {
			return fmt.Errorf("FILE output requires only local file references")
		}
		seen := map[string]bool{}
		for _, material := range result.Materials {
			if err := ValidateMaterialDetails(material.MaterialDetails); err != nil {
				return err
			}
			ref := material.LocalFileRef
			if ref == nil || strings.TrimSpace(material.Title) == "" || utf8.RuneCountInString(material.Title) > 256 || material.Content != nil || material.FileID != "" || material.ArtifactID != "" || material.Name != "" || material.Type != "" || material.Source != "" || material.Version != 0 || material.Category != "" || material.Reason != "" || material.VerificationStatus != "" {
				return fmt.Errorf("invalid local file reference")
			}
			p := ref.RelativePath
			if p == "" || len(p) > 4096 || p == "." || p == ".." || path.IsAbs(p) || path.Clean(p) != p || strings.HasPrefix(p, "../") || strings.ContainsAny(p, "\\\x00\r\n\t:%?#") || ref.Evidence.Kind != "reply_link" || seen[p] {
				return fmt.Errorf("invalid local file path")
			}
			seen[p] = true
		}
		return nil
	}
	if result.Content != nil || len(result.Data) > 0 || result.Materials != nil {
		return fmt.Errorf("output %s requires file or url only", result.OutputID)
	}
	if result.Type == "FILE" {
		if result.File == nil || result.URL != nil {
			return fmt.Errorf("FILE output %s requires a single file only", result.OutputID)
		}
		file := result.File
		if strings.TrimSpace(file.FileID) == "" || len(file.FileID) > 128 || strings.TrimSpace(file.Name) == "" || utf8.RuneCountInString(file.Name) > 200 || strings.ContainsAny(file.Name, `/\`) {
			return fmt.Errorf("invalid file identity or name")
		}
		if !fileExtensionAllowed(fileFormatOf(declaration), file.Name) {
			return fmt.Errorf("file name extension does not match declared format")
		}
		return nil
	}
	if result.URL == nil || result.File != nil {
		return fmt.Errorf("LINK output %s requires url only", result.OutputID)
	}
	address := *result.URL
	parsed, err := url.Parse(address)
	if err != nil || utf8.RuneCountInString(address) > 2048 || !parsed.IsAbs() || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return fmt.Errorf("link requires an absolute HTTP(S) URL without user information, limited to 2048 characters")
	}
	return nil
}

func fileExtensionAllowed(format, name string) bool {
	if format == "ANY" {
		return true
	}
	extension := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	var allowed []string
	switch format {
	case "PDF", "DOCX", "XLSX", "PPTX", "CSV", "ZIP":
		allowed = []string{strings.ToLower(format)}
	case "IMAGE":
		allowed = []string{"png", "jpg", "jpeg", "gif", "webp", "svg", "avif", "bmp"}
	case "AUDIO":
		allowed = []string{"mp3", "wav", "ogg", "m4a", "flac", "aac"}
	case "VIDEO":
		allowed = []string{"mp4", "webm", "mov", "avi", "mkv"}
	}
	for _, candidate := range allowed {
		if extension == candidate {
			return true
		}
	}
	return false
}
