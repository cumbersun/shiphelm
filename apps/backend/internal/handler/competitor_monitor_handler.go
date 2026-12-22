package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func competitorMonitorRoutes(sc *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodPost, Path: "/competitor-monitor/reports", Handler: PostCompetitorMonitorReportHandler(sc)},
		{Method: http.MethodPost, Path: "/lark/competitor-monitor/card-actions", Handler: PostCompetitorMonitorCardActionHandler(sc)},
	}
}

func competitorMonitorService(sc *svc.ServiceContext) *competitormonitor.Service {
	if sc == nil {
		return nil
	}
	return sc.CompetitorMonitor
}
func PostCompetitorMonitorReportHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return competitorMonitorService(sc).ReportHTTP
}
func PostCompetitorMonitorCardActionHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return competitorMonitorService(sc).CallbackHTTP
}
