package protocol

import (
	"encoding/hex"
	"errors"
	"strings"
)

const MaxSkillPackageBytes = 20 << 20

func (ref SkillRef) ValidatePackage() error {
	digest, err := hex.DecodeString(ref.Digest)
	if err != nil || len(digest) != 32 || ref.Digest != strings.ToLower(ref.Digest) || ref.Source != "platform" || ref.SkillID == "" || len(ref.SkillID) > 128 || ref.Version == "" || len(ref.Version) > 128 || ref.PackageObjectID == "" || len(ref.PackageObjectID) > 128 {
		return errors.New("invalid skill package reference")
	}
	return nil
}
