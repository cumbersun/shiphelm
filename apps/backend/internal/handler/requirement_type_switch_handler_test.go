package handler

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
)

func TestRequirementTypeSwitchErrorStatus(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"not found", errors.New("requirement not found"), http.StatusNotFound},
		{"permission", logic.ErrPermRequirementTypeSwitch, http.StatusForbidden},
		{"source version", fmt.Errorf("wrap: %w", logic.ErrObjectVersionConflict), http.StatusConflict},
		{"plan expired", logic.ErrRequirementTypeSwitchExpired, http.StatusConflict},
		{"busy", logic.ErrRequirementTypeSwitchBusy, http.StatusConflict},
		{"key reused", logic.ErrRequirementTypeSwitchKeyReused, http.StatusConflict},
		{"cooling", logic.ErrRequirementTypeSwitchCooling, http.StatusTooManyRequests},
		{"validation", errors.New("仅支持常规需求与快速优化之间切换"), http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := requirementTypeSwitchErrorStatus(tc.err); got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
		})
	}
}
