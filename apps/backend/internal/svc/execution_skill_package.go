package svc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strconv"
	"strings"
)

// ResolveExecutionSkillPackage is called only after user-level Skill Hub authorization.
// Freeze the package object and the actual ZIP digest, never a presigned URL.
func (s *ServiceContext) ResolveExecutionSkillPackage(ctx context.Context, id string) (protocol.SkillRef, error) {
	ref := protocol.SkillRef{SkillID: id, Source: "platform"}
	if s.DefaultDB == nil || s.StorageObjectsModel == nil || s.StorageClient == nil {
		return ref, localconversation.ErrSkillPackageRead
	}
	var version struct {
		PackageObjectID string
		VersionNo       int64
	}
	err := s.DefaultDB.WithContext(ctx).Raw(`SELECT package_object_id::text, version_no FROM public.skill_versions WHERE skill_id=? AND package_object_id IS NOT NULL ORDER BY version_no DESC LIMIT 1`, id).Scan(&version).Error
	if err != nil {
		return ref, err
	}
	if version.PackageObjectID == "" {
		return ref, localconversation.ErrSkillPackageMissing
	}
	object, err := s.StorageObjectsModel.FindOne(ctx, version.PackageObjectID)
	if err != nil {
		if model.IsNotFound(err) {
			return ref, localconversation.ErrSkillPackageInvalid
		}
		return ref, localconversation.ErrSkillPackageRead
	}
	if object.DeletedAt.Valid || object.Status != "ACTIVE" || strings.TrimSpace(object.ObjectKey) == "" || !object.SizeBytes.Valid || object.SizeBytes.Int64 <= 0 || object.SizeBytes.Int64 > protocol.MaxSkillPackageBytes {
		return ref, localconversation.ErrSkillPackageInvalid
	}
	data, err := s.StorageClient.Get(ctx, object.ObjectKey)
	if err != nil {
		return ref, localconversation.ErrSkillPackageRead
	}
	if len(data) == 0 || len(data) > protocol.MaxSkillPackageBytes {
		return ref, localconversation.ErrSkillPackageInvalid
	}
	ref.PackageObjectID = version.PackageObjectID
	ref.Version = strconv.FormatInt(version.VersionNo, 10)
	ref.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
	return ref, ref.ValidatePackage()
}

// The caller first verifies this exact reference is bound to the authenticated Gateway's run.
func (s *ServiceContext) SignExecutionSkillPackage(ctx context.Context, r protocol.SkillResolvePayload) (string, error) {
	ref := protocol.SkillRef{SkillID: r.SkillID, Version: r.Version, Digest: r.Digest, PackageObjectID: r.PackageObjectID, Source: "platform"}
	if err := ref.ValidatePackage(); err != nil {
		return "", err
	}
	if s.DefaultDB == nil || s.StorageObjectsModel == nil || s.StorageClient == nil {
		return "", errors.New("Skill package storage unavailable")
	}
	var count int64
	if err := s.DefaultDB.WithContext(ctx).Raw(`SELECT count(*) FROM public.skill_versions WHERE skill_id=? AND package_object_id=? AND version_no::text=?`, r.SkillID, r.PackageObjectID, r.Version).Scan(&count).Error; err != nil {
		return "", err
	}
	if count != 1 {
		return "", errors.New("requested skill package version unavailable")
	}
	object, err := s.StorageObjectsModel.FindOne(ctx, r.PackageObjectID)
	if err != nil {
		return "", err
	}
	if object.DeletedAt.Valid {
		return "", errors.New("skill package deleted")
	}
	return s.StorageClient.SignURL(ctx, object.ObjectKey, s.skillDownloadURLTTL())
}
