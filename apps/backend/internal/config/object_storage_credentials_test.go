package config

import "testing"

func TestNormalizeS3StorageUsesContainerIdentity(t *testing.T) {
	for _, key := range []string{"OBJECT_STORAGE_PROVIDER", "COS_PROVIDER", "COS_BUCKET", "COS_SECRET_ID", "COS_SECRET_KEY"} {
		t.Setenv(key, "")
	}
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("AWS_ACCESS_KEY_ID", "legacy-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "legacy-secret")
	t.Setenv("IMAGE_BED_ACCESS_KEY", "legacy-image-key")
	t.Setenv("IMAGE_BED_SECRET_KEY", "legacy-image-secret")
	var cfg Config
	cfg.NormalizeObjectStorage()
	cfg.NormalizeImageBed()
	if cfg.ObjectStorage.Provider != "s3" || !cfg.ObjectStorageEnabled() {
		t.Fatalf("S3 bucket was not enabled with the S3 provider: %q", cfg.ObjectStorage.Provider)
	}
	if cfg.ObjectStorage.AccessKey != "" || cfg.ObjectStorage.SecretKey != "" || cfg.ImageBed.AccessKey != "" || cfg.ImageBed.SecretKey != "" {
		t.Fatal("S3 normalization copied legacy static credentials")
	}
}

func TestNormalizeCOSStorageKeepsLegacyConfiguration(t *testing.T) {
	t.Setenv("OBJECT_STORAGE_PROVIDER", "")
	t.Setenv("COS_PROVIDER", "")
	t.Setenv("COS_BUCKET", "cos-bucket")
	t.Setenv("COS_SECRET_ID", "cos-key")
	t.Setenv("COS_SECRET_KEY", "cos-secret")
	var cfg Config
	cfg.NormalizeObjectStorage()
	if cfg.ObjectStorage.Provider != "cos" || cfg.ObjectStorage.AccessKey != "cos-key" || cfg.ObjectStorage.SecretKey != "cos-secret" {
		t.Fatal("COS configuration no longer resolves its existing credentials")
	}
}
