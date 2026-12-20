package handler

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

func (a *API) Healthz(ctx context.Context, c *app.RequestContext) {
	c.JSON(consts.StatusOK, map[string]any{
		"ok":              true,
		"canvasRevisions": true,
		"canvasScenes":    true,
		"canvasRelations": true,
		"storyCanvas":     true,
		"agentTimeline":   true,
		"agentRelations":  true,
		"service":         "noveleditor",
		"llm":             a.LLM.Enabled(),
		"provider":        a.Cfg.LLM.Provider,
		"model":           a.Cfg.LLM.Model,
		"tts":             a.Cfg.TTS.EnabledOn(),
		"ttsProvider":     "edge",
	})
}
