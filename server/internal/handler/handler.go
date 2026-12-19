package handler

import (
	"sync"

	"gorm.io/gorm"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/llm"
)

type API struct {
	DB  *gorm.DB
	Cfg config.Config
	LLM *llm.Client

	relationPreviews relationPreviewCache
	genMu            sync.Mutex
	genOn            map[string]bool
}

func New(db *gorm.DB, cfg config.Config) *API {
	return &API{
		DB:    db,
		Cfg:   cfg,
		LLM:   llm.New(cfg.LLM),
		genOn: map[string]bool{},
	}
}

type canvasDoc struct {
	Nodes    []canvasNode `json:"nodes"`
	Edges    []canvasEdge `json:"edges"`
	Viewport any          `json:"viewport,omitempty"`
}

type canvasNode struct {
	ID       string  `json:"id"`
	EntityID string  `json:"entityId"`
	Kind     string  `json:"kind"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
}

type canvasEdge struct {
	ID         string `json:"id"`
	RelationID string `json:"relationId"`
	Source     string `json:"source"`
	Target     string `json:"target"`
}

func emptyCanvas() string {
	return `{"nodes":[],"edges":[]}`
}
