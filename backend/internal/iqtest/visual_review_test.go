package iqtest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const validVisualJSON = `{"pelican":{"score":23,"reason":"长喙和喉囊清楚，头颈连接完整"},"bicycle":{"score":23,"reason":"双轮、车架、车把、脚踏可辨"},"riding":{"score":26,"reason":"鸟坐车座，脚接触脚踏，翅膀扶车把"},"anatomy":{"score":9,"reason":"轮廓连贯"},"clarity":{"score":9,"reason":"主体完整"},"critical_errors":[],"confidence":"high","summary":"结构与骑乘关系清楚"}`

func TestSVGShapeCountCannotReplaceVisualReview(t *testing.T) {
	result := JudgeSVG(Capture{Complete: true, Success: true, Text: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path d="M0 0L100 100"/></svg>`}, SVGOptions{MinShapes: 100, MinScore: 100})
	require.Equal(t, OutcomeSkipped, result.Outcome)
	require.Equal(t, ReasonVisualReviewRequired, result.Reason)
	require.Zero(t, result.Score)
}

func TestVisualRubricGates(t *testing.T) {
	v, score, pass, err := decodeVisualAssessment(validVisualJSON)
	require.NoError(t, err)
	require.True(t, pass)
	require.Equal(t, 90, score)
	require.NotNil(t, v)
	for _, tc := range []struct {
		name, reply string
		invalid     bool
	}{
		{"malformed", "pass: 100", true},
		{"no evidence", strings.Replace(validVisualJSON, `"reason":"轮廓连贯"`, `"reason":""`, 1), true},
		{"missing score", strings.Replace(validVisualJSON, `"score":9,`, "", 1), true},
		{"out of range", strings.Replace(validVisualJSON, `"score":23`, `"score":100`, 1), true},
		{"low confidence", strings.Replace(validVisualJSON, `"high"`, `"low"`, 1), true},
		{"missing defects field", strings.Replace(validVisualJSON, `"critical_errors":[],`, "", 1), true},
		{"critical defect overrides high score", strings.Replace(validVisualJSON, `"critical_errors":[]`, `"critical_errors":["major_structure_error"]`, 1), false},
		{"core minimum overrides total", strings.Replace(validVisualJSON, `"score":26`, `"score":17`, 1), false},
		{"total below threshold", strings.ReplaceAll(validVisualJSON, `"score":23`, `"score":15`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, passed, err := decodeVisualAssessment(tc.reply)
			require.False(t, passed)
			if tc.invalid {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
