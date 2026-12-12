package iqtest

import (
	"encoding/json"
	"errors"
	"strings"
)

// Historical SVG rubric and stored metrics. No new images are generated or reviewed.
const VisualRubricVersion = "pelican-vision-v1"
const visualPassScore = 75

type VisualCriterion struct {
	Score  *int   `json:"score"`
	Reason string `json:"reason"`
}
type VisualAssessment struct {
	Pelican        VisualCriterion `json:"pelican"`
	Bicycle        VisualCriterion `json:"bicycle"`
	Riding         VisualCriterion `json:"riding"`
	Anatomy        VisualCriterion `json:"anatomy"`
	Clarity        VisualCriterion `json:"clarity"`
	CriticalErrors []string        `json:"critical_errors"`
	Confidence     string          `json:"confidence"`
	Summary        string          `json:"summary"`
}
type VisualReview struct {
	Status            string            `json:"status"`
	ReviewerAccountID int64             `json:"reviewer_account_id,omitempty"`
	Model             string            `json:"model"`
	Rubric            string            `json:"rubric"`
	PassThreshold     int               `json:"pass_threshold"`
	ImageSHA256       string            `json:"image_sha256,omitempty"`
	Width             int               `json:"width,omitempty"`
	Height            int               `json:"height,omitempty"`
	Assessment        *VisualAssessment `json:"assessment,omitempty"`
}
type SVGReviewMetrics struct {
	EvaluationVersion string        `json:"evaluation_version"`
	Static            SVGMetrics    `json:"static"`
	Requests          int           `json:"requests"`
	Visual            *VisualReview `json:"visual,omitempty"`
}

// decodeVisualAssessment rejects incomplete or contradictory machine output.
// The model never decides pass/fail directly: gates below are enforced in Go.
func decodeVisualAssessment(text string) (*VisualAssessment, int, bool, error) {
	text = strings.TrimSpace(stripReasoning(text))
	if strings.HasPrefix(text, "```") {
		if i := strings.IndexByte(text, '\n'); i >= 0 && strings.HasSuffix(text, "```") {
			text = strings.TrimSpace(text[i+1 : len(text)-3])
		}
	}
	if len(text) > 16000 {
		return nil, 0, false, errors.New("review response is too large")
	}
	var v VisualAssessment
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return nil, 0, false, errors.New("review returned invalid JSON")
	}
	scores := []VisualCriterion{v.Pelican, v.Bicycle, v.Riding, v.Anatomy, v.Clarity}
	maxima := []int{25, 25, 30, 10, 10}
	total := 0
	for i, c := range scores {
		if c.Score == nil || *c.Score < 0 || *c.Score > maxima[i] || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 1500 {
			return nil, 0, false, errors.New("review has missing or invalid rubric evidence")
		}
		total += *c.Score
	}
	if v.CriticalErrors == nil || len(v.CriticalErrors) > 4 || strings.TrimSpace(v.Summary) == "" || len(v.Summary) > 2000 {
		return nil, 0, false, errors.New("review is missing required conclusions")
	}
	for _, issue := range v.CriticalErrors {
		switch issue {
		case "pelican_missing", "bicycle_missing", "not_riding", "major_structure_error":
		default:
			return nil, 0, false, errors.New("unknown critical issue")
		}
	}
	if v.Confidence != "high" && v.Confidence != "medium" {
		return nil, 0, false, errors.New("review could not judge the image confidently")
	}
	passed := total >= visualPassScore && *v.Pelican.Score >= 15 && *v.Bicycle.Score >= 15 && *v.Riding.Score >= 18 && len(v.CriticalErrors) == 0
	return &v, total, passed, nil
}
