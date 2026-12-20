package handler

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	edgetts "github.com/afeiship/go-edgetts"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
)

var ttsNovelVoices = []map[string]string{
	{"id": "zh-CN-XiaoxiaoNeural", "label": "晓晓 · 温暖女声", "hint": "小说 / 新闻"},
	{"id": "zh-CN-XiaoyiNeural", "label": "晓伊 · 活泼女声", "hint": "卡通 / 小说"},
	{"id": "zh-CN-YunxiNeural", "label": "云希 · 男声讲述", "hint": "叙事"},
	{"id": "zh-CN-YunyangNeural", "label": "云扬 · 沉稳男声", "hint": "新闻播报"},
	{"id": "zh-CN-YunjianNeural", "label": "云健 · 体育解说感", "hint": "激情"},
}

func (a *API) TTSMeta(ctx context.Context, c *app.RequestContext) {
	on := a.Cfg.TTS.EnabledOn()
	c.JSON(consts.StatusOK, map[string]any{
		"enabled":      on,
		"provider":     "edge",
		"defaultVoice": a.Cfg.TTS.DefaultVoice,
		"maxRunes":     a.Cfg.TTS.MaxRunes,
		"voices":       ttsNovelVoices,
	})
}

type ttsSpeakReq struct {
	Text  string  `json:"text"`
	Voice string  `json:"voice"`
	Rate  string  `json:"rate"`
	RateF float64 `json:"rateSlider"`
}

func normalizeEdgeRate(rate string, slider float64) string {
	rate = strings.TrimSpace(rate)
	if rate != "" {
		return rate
	}
	if slider <= 0 {
		return "+0%"
	}
	pct := int((slider - 1) * 100)
	if pct == 0 {
		return "+0%"
	}
	if pct > 0 {
		return "+" + strconv.Itoa(pct) + "%"
	}
	return strconv.Itoa(pct) + "%"
}

func voiceAllowed(id string) bool {
	id = strings.TrimSpace(id)
	for _, v := range ttsNovelVoices {
		if v["id"] == id {
			return true
		}
	}
	return false
}

func (a *API) TTSSpeak(ctx context.Context, c *app.RequestContext) {
	if !a.Cfg.TTS.EnabledOn() {
		httperr.Code(c, consts.StatusServiceUnavailable, httperr.InternalCode)
		return
	}
	var req ttsSpeakReq
	if err := json.Unmarshal(c.Request.Body(), &req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		httperr.BadRequest(c, "缺少朗读文本")
		return
	}
	if utf8.RuneCountInString(text) > a.Cfg.TTS.MaxRunes {
		httperr.BadRequest(c, "单句过长，请缩短后再朗读")
		return
	}
	voice := strings.TrimSpace(req.Voice)
	if voice == "" {
		voice = a.Cfg.TTS.DefaultVoice
	}
	if !voiceAllowed(voice) {
		httperr.BadRequest(c, "不支持的发音人")
		return
	}
	_ = normalizeEdgeRate(req.Rate, req.RateF)

	synthCtx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	audio, err := edgetts.Synthesize(synthCtx, text, voice)
	if err != nil || len(audio) == 0 {
		httperr.Write(c, consts.StatusBadGateway, httperr.InternalCode, "语音合成失败，请检查服务器能否访问微软语音服务")
		return
	}
	c.Header("Content-Type", "audio/mpeg")
	c.Header("Cache-Control", "no-store")
	c.Status(consts.StatusOK)
	c.Write(audio)
}