package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/review"
)

const (
	defaultReviewRoundLimit = 20
	maxReviewRoundLimit     = 100
)

func parseReviewPagination(query url.Values) (int, int, error) {
	offset, err := parseReviewInteger(query.Get("offset"), "分页起始位置", 0, true)
	if err != nil {
		return 0, 0, err
	}
	limit, err := parseReviewInteger(query.Get("limit"), "分页数量", defaultReviewRoundLimit, false)
	if err != nil {
		return 0, 0, err
	}
	if limit > maxReviewRoundLimit {
		return 0, 0, fmt.Errorf("分页数量不能超过 %d", maxReviewRoundLimit)
	}
	return offset, limit, nil
}

func parseReviewInteger(raw, name string, defaultValue int, allowZero bool) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return defaultValue, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 || (!allowZero && value == 0) {
		return 0, fmt.Errorf("%s无效", name)
	}
	return value, nil
}

func validateQualityMutationGuard(value review.QualityMutationGuard) bool {
	return strings.TrimSpace(value.CycleID) != "" &&
		strings.TrimSpace(value.RoundID) != "" &&
		strings.TrimSpace(value.ExpectedArtifactID) != "" &&
		strings.TrimSpace(value.ExpectedChecksum) != ""
}

func validateQualityRetryGuard(value review.QualityMutationGuard) bool {
	return strings.TrimSpace(value.CycleID) != "" &&
		strings.TrimSpace(value.ExpectedArtifactID) != "" &&
		strings.TrimSpace(value.ExpectedChecksum) != ""
}

func writeReviewValidationError(r *http.Request, w http.ResponseWriter, message string) {
	writeLifecycleErrorWithData(r, w, http.StatusBadRequest, review.UserFacingMessage("VALIDATION_FAILED", message), review.ReviewErrorData{
		Code:      "VALIDATION_FAILED",
		Retryable: false,
	})
}
