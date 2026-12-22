package logic

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/productacceptance"
)

func acceptanceSourceOptions(conf *config.Config, module config.ProductAcceptanceReviewConf) productacceptance.SourceOptions {
	out := productacceptance.SourceOptions{
		TemplateKeys:             append([]string{}, module.TemplateKeys...),
		Schedule:                 module.Schedule,
		ExcludedBusinesses:       productacceptance.BusinessScope{Level1IDs: append([]string(nil), module.ExcludedBusinesses.Level1IDs...), Level2IDs: append([]string(nil), module.ExcludedBusinesses.Level2IDs...)},
		SkipLeaderBusinesses:     productacceptance.BusinessScope{Level1IDs: append([]string(nil), module.SkipLeaderBusinesses.Level1IDs...), Level2IDs: append([]string(nil), module.SkipLeaderBusinesses.Level2IDs...)},
		ReadBusinessFromNewTable: conf.ReadsRequirementBusinessFromNewTable(),
		AssetSources:             []productacceptance.AssetSource{},
	}
	if template, err := buildObjectStoragePublicURL(conf.ObjectStorage, "{key}"); err == nil && conf.ObjectStorage.Bucket != "" {
		out.AssetSources = append(out.AssetSources, productacceptance.AssetSource{Kind: "storage", Bucket: conf.ObjectStorage.Bucket, PublicURLTemplate: template})
	}
	if template := conf.ImageBedPublicURLTemplate(); template != "" && conf.ImageBedBucket() != "" {
		out.AssetSources = append(out.AssetSources, productacceptance.AssetSource{Kind: "image_bed", Bucket: conf.ImageBedBucket(), PublicURLTemplate: template})
	}
	return out
}
