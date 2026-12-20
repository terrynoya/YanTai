//go:build integration

package handler

import (
	"context"
	"testing"

	edgetts "github.com/afeiship/go-edgetts"
)

func TestEdgeTTSStream(t *testing.T) {
	t.Parallel()
	audio, err := edgetts.Synthesize(context.Background(), "你好世界", "zh-CN-XiaoxiaoNeural")
	if err != nil {
		t.Fatalf("synthesize: %v", err)
	}
	if len(audio) < 200 {
		t.Fatalf("audio too short: %d bytes", len(audio))
	}
}