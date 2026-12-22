package competitormonitor

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

var targetChatPattern = regexp.MustCompile(`^oc_[A-Za-z0-9_-]{1,128}$`)

func validateBusinessRoutes(routes []BusinessRoute) error {
	if len(routes) > len(taxonomy) {
		return fmt.Errorf("BusinessRoutes exceeds %d business routes", len(taxonomy))
	}
	businesses, keys := map[string]bool{}, map[string]bool{}
	for _, route := range routes {
		if _, err := uuid.Parse(route.BusinessID); err != nil || businesses[route.BusinessID] {
			return fmt.Errorf("BusinessRoutes requires unique business UUIDs")
		}
		businesses[route.BusinessID] = true
		if !targetChatPattern.MatchString(route.ChatID) || len(route.TaxonomyKeys) == 0 || len(route.TaxonomyKeys) > len(taxonomy) {
			return fmt.Errorf("BusinessRoutes requires chat_id and TaxonomyKeys")
		}
		if strings.EqualFold(route.LarkUserKey, "all") {
			return fmt.Errorf("lark_user_key must identify an individual")
		}
		for _, key := range route.TaxonomyKeys {
			if !taxonomy[key] || keys[key] {
				return fmt.Errorf("BusinessRoutes requires known, unique taxonomy keys")
			}
			keys[key] = true
		}
	}
	return nil
}

// Snapshot values override only routing. Authorization, application identity,
// tenant, push switches and filtering always come from the server monitor.
func reportMonitor(m Monitor, r Report) Monitor {
	if r.RouteSnapshot == nil {
		return m
	}
	m.BusinessRoutes = nil
	for _, route := range r.RouteSnapshot.BusinessRoutes {
		m.BusinessRoutes = append(m.BusinessRoutes, BusinessRoute{
			BusinessID: route.BusinessID, BusinessName: route.BusinessName, ChatID: route.ChatID, LarkUserKey: route.LarkUserKey,
			TaxonomyKeys: append([]string(nil), route.TaxonomyKeys...),
		})
	}
	return m
}

type routeBusinessChecker interface {
	CanRouteBusiness(context.Context, string, string) (bool, error)
}

type routeChatChecker interface {
	CanNotifyChat(context.Context, string) (bool, error)
}

func (s *Service) validateSnapshotTargets(ctx context.Context, m Monitor, r Report) error {
	if r.RouteSnapshot == nil {
		if r.RunState == "reported" && len(r.Items) > 0 && len(m.BusinessRoutes) == 0 && len(m.FallbackRoutes) == 0 {
			return fmt.Errorf("%w: route_snapshot required", ErrInvalid)
		}
		return nil
	}
	// Older Skill snapshots include the whole route file. Only destinations
	// reachable from this report can be used by Prepare or a subsequent retry.
	used := map[string]bool{}
	for _, item := range r.Items {
		if item.Taxonomy != nil {
			used[*item.Taxonomy] = true
		}
	}
	businesses, canCheckBusinesses := s.Directory.(routeBusinessChecker)
	chats, canCheckChats := s.Messenger.(routeChatChecker)
	validationCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	checked := map[string]bool{}
	for _, route := range reportMonitor(m, r).BusinessRoutes {
		if !slices.ContainsFunc(route.TaxonomyKeys, func(key string) bool { return used[key] }) {
			continue
		}
		if !canCheckBusinesses || !canCheckChats {
			return ErrUnavailable
		}
		allowed, err := businesses.CanRouteBusiness(validationCtx, m.SpaceID, route.BusinessID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
		if checked[route.ChatID] {
			continue
		}
		allowed, err = chats.CanNotifyChat(validationCtx, route.ChatID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
		checked[route.ChatID] = true
	}
	return nil
}
