package main

import (
	"log"

	"github.com/cloudwego/hertz/pkg/app/server"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/db"
	"noveleditor/server/internal/handler"
	"noveleditor/server/internal/mw"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	gdb, err := db.Open(cfg.DB.Path)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}

	h := server.Default(
		server.WithHostPorts(cfg.Listen),
		server.WithMaxRequestBodySize(12*1024*1024),
	)
	api := handler.New(gdb, cfg)
	api.SeedDevWork()
	if err := api.RepairTimeline(); err != nil {
		log.Fatalf("timeline migration: %v", err)
	}
	h.Use(mw.CORS())
	h.Use(mw.DevAuth(cfg.DevToken))
	h.Use(api.LeaseGuard())
	h.GET("/healthz", api.Healthz)

	v1 := h.Group("/api/v1")
	v1.GET("/works", api.ListWorks)
	v1.POST("/works", api.CreateWork)
	v1.GET("/works/:id", api.GetWork)
	v1.PUT("/works/:id", api.UpdateWork)
	v1.POST("/works/:id/characters", api.CreateCharacter)
	v1.POST("/works/:id/relations", api.CreateRelation)
	v1.POST("/works/:id/relations/:relation/stages", api.AddRelationStage)
	v1.POST("/works/:id/chapters", api.CreateChapter)
	v1.POST("/works/:id/pages", api.CreatePage)
	v1.POST("/works/:id/import", api.ImportWork)
	v1.POST("/works/:id/lease", api.TakeLease)
	v1.GET("/works/:id/review", api.GetReview)
	v1.POST("/works/:id/agent/timeline", api.CommitAgentTimeline)
	v1.GET("/works/:id/story-canvas/revisions", api.RevisionStatus)
	v1.POST("/works/:id/story-canvas/changes/:change/undo", api.CanvasRevisionCommit)
	v1.POST("/works/:id/story-canvas/revisions/:preview/discard", api.DiscardRevision)
	v1.GET("/works/:id/story-canvas/scenes", api.CanvasScenes)
	v1.GET("/works/:id/story-canvas/causes", api.CanvasCauses)
	v1.GET("/works/:id/story-canvas/relations", api.CanvasRelations)
	v1.POST("/works/:id/story-canvas/changes/preview", api.PreviewCanvasRelation)
	v1.POST("/works/:id/story-canvas/changes/commit", api.CommitCanvasRelation)
	v1.GET("/works/:id/story-canvas/overview", api.StoryCanvas)
	v1.GET("/works/:id/story-canvas/chapters/:chapter", api.StoryCanvas)
	v1.GET("/works/:id/story-canvas/events/:event/evidence", api.StoryCanvas)
	v1.GET("/works/:id/timeline", api.GetTimeline)
	v1.GET("/works/:id/timeline/state", api.TimelineState)
	v1.POST("/works/:id/timeline/changes/:change/undo", api.UndoTimeline)
	v1.POST("/threads/:id/detach", api.DetachThreadPoint)
	v1.POST("/threads/:id/mention", api.MentionThread)
	v1.POST("/threads/:id/reopen", api.ReopenThread)
	v1.POST("/works/:id/timeline/changes/preview", api.PreviewTimeline)
	v1.POST("/works/:id/timeline/changes", api.ChangeTimeline)
	v1.GET("/works/:id/search", api.SearchWork)
	v1.GET("/works/:id/overview", api.GetOverview)
	v1.POST("/works/:id/manifest", api.PreviewManifest)
	v1.GET("/works/:id/outlines", api.ListOutlines)
	v1.POST("/works/:id/outlines", api.UpsertOutline)
	v1.GET("/works/:id/scenes", api.ListScenes)
	v1.POST("/works/:id/scenes", api.UpsertScene)
	v1.POST("/works/:id/scenes/reorder", api.ReorderScenes)
	v1.POST("/works/:id/scenes/allocate", api.AllocateScenes)
	v1.POST("/works/:id/scenes/ack-stale", api.AckSceneStale)
	v1.DELETE("/scenes/:id", api.DeleteScene)
	v1.GET("/works/:id/snapshots", api.ListSnapshots)
	v1.POST("/works/:id/snapshots", api.CreateSnapshot)
	v1.GET("/characters/:id/ledger", api.CharacterLedger)
	v1.POST("/snapshots/:id/restore", api.RestoreSnapshot)
	v1.GET("/works/:id/proposals", api.ListProposals)
	v1.POST("/proposals/:id/accept", api.AcceptProposal)
	v1.POST("/proposals/:id/reject", api.RejectProposal)
	v1.POST("/works/:id/threads", api.CreateNarrativeThread)
	v1.POST("/threads/:id/resolve", api.ResolveThread)
	v1.POST("/threads/:id/defer", api.DeferThread)
	v1.POST("/chapters/:id/restore", api.RestoreVersion)
	v1.PUT("/characters/:id", api.UpdateCharacter)
	v1.POST("/characters/:id/pin", api.PinCharacter)
	v1.POST("/characters/:id/ignore", api.IgnoreCharacter)
	v1.POST("/characters/:id/merge", api.MergeCharacter)
	v1.POST("/characters/:id/split", api.SplitCharacter)
	v1.PUT("/pages/:id/canvas", api.PutCanvas)
	v1.PUT("/chapters/:id", api.UpdateChapter)
	v1.POST("/chapters/:id/confirm", api.ConfirmChapter)
	v1.POST("/chapters/:id/reopen", api.ReopenChapter)
	v1.GET("/chapters/:id/versions", api.ListVersions)
	v1.POST("/chapters/:id/versions", api.CreateVersion)
	v1.GET("/chapters/:id/versions/:versionId", api.GetVersion)
	v1.GET("/chapters/:id/diff", api.DiffChapter)
	v1.GET("/chapters/:id/rail", api.GetChapterRail)
	v1.POST("/agent/threads", api.CreateThread)
	v1.POST("/agent/threads/:id/run", api.RunThread)
	v1.POST("/agent/drafts", api.UpsertDraft)
	v1.POST("/agent/drafts/:id/accept", api.AcceptDraft)
	v1.GET("/tts/meta", api.TTSMeta)
	v1.POST("/tts/speak", api.TTSSpeak)

	log.Printf("NovelEditor %s  config=%s  db=%s  llm=%s/%s enabled=%v  tts=%v",
		cfg.Listen, cfg.Path, cfg.DB.Path, cfg.LLM.Provider, cfg.LLM.Model, api.LLM.Enabled(), cfg.TTS.EnabledOn())
	h.Spin()
}
