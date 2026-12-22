package competitormonitor

import (
	"context"
	"fmt"
	"strings"
)

func validateFallbackRoutes(routes []FallbackRoute) error {
	seen := map[string]bool{}
	for _, route := range routes {
		if !targetChatPattern.MatchString(route.ChatID) || len(route.TaxonomyKeys) == 0 {
			return fmt.Errorf("FallbackRoutes requires ChatID and TaxonomyKeys")
		}
		if key := route.LarkUserKey; key != "" && (len(key) > 64 || !larkUserIDPattern.MatchString(key) || strings.EqualFold(key, "all")) {
			return fmt.Errorf("FallbackRoutes requires a valid individual lark_user_key")
		}
		for _, key := range route.TaxonomyKeys {
			if !taxonomy[key] || seen[key] {
				return fmt.Errorf("FallbackRoutes requires known, unique taxonomy keys")
			}
			seen[key] = true
		}
	}
	return nil
}

func (m Monitor) fallbackForTaxonomy(key string) (FallbackRoute, bool) {
	for _, route := range m.FallbackRoutes {
		for _, candidate := range route.TaxonomyKeys {
			if key == candidate {
				return route, true
			}
		}
	}
	return FallbackRoute{}, false
}

func mentionableID(owner Owner) string {
	if larkUserIDPattern.MatchString(owner.LarkUserID) && !strings.EqualFold(owner.LarkUserID, "all") {
		return owner.LarkUserID
	}
	return ""
}

type fallbackOwnerDirectory interface {
	ResolveFallbackOwner(context.Context, string) (Owner, error)
}

func (s *Service) resolveNotificationOwners(ctx context.Context, m Monitor, key string) (Routing, error) {
	business, mapped := m.routeForTaxonomy(key)
	userKey := business.LarkUserKey
	if !mapped {
		if route, ok := m.fallbackForTaxonomy(key); ok {
			userKey = route.LarkUserKey
		}
	}
	if userKey != "" {
		directory, ok := s.Directory.(fallbackOwnerDirectory)
		if !ok {
			return Routing{}, ErrUnavailable
		}
		owner, err := directory.ResolveFallbackOwner(ctx, userKey)
		if err != nil {
			return Routing{}, err
		}
		if mentionableID(owner) == "" {
			return Routing{}, fmt.Errorf("%w: configured user has no usable Lark identity", ErrUnavailable)
		}
		return Routing{BusinessID: business.BusinessID, BusinessName: business.BusinessName, Owners: []Owner{owner}}, nil
	}
	if !mapped {
		return Routing{}, nil
	}
	return s.Directory.Resolve(ctx, m, key)
}

func (s *Service) validateFallbackChat(ctx context.Context, chat string) error {
	checker, ok := s.Messenger.(routeChatChecker)
	if !ok {
		return ErrUnavailable
	}
	allowed, err := checker.CanNotifyChat(ctx, chat)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}
