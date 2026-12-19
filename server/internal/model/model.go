package model

import "time"

type Work struct {
	ID                      string    `gorm:"primaryKey;size:36" json:"id"`
	Title                   string    `gorm:"size:200;not null" json:"title"`
	Genre                   string    `gorm:"size:80" json:"genre"`
	Audience                string    `gorm:"size:40" json:"audience"`
	Language                string    `gorm:"size:40" json:"language"`
	POV                     string    `gorm:"size:40" json:"pov"`
	ChapterCount            int       `json:"chapterCount"`
	TargetWords             int       `json:"targetWords"`
	WordsPerChapterOverride int       `json:"wordsPerChapterOverride"`
	WordsPerChapterLocked   bool      `json:"wordsPerChapterLocked"`
	StyleGuide              string    `gorm:"type:text" json:"styleGuide"`
	ThemeOneLiner           string    `gorm:"size:400" json:"themeOneLiner"`
	CreatedAt               time.Time `json:"createdAt"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

type WorkLease struct {
	WorkID  string    `gorm:"primaryKey;size:36" json:"workId"`
	LeaseID string    `gorm:"size:36;not null" json:"leaseId"`
	Until   time.Time `json:"until"`
}

type Page struct {
	ID         string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID     string    `gorm:"size:36;index;not null" json:"workId"`
	Title      string    `gorm:"size:200;not null" json:"title"`
	Kind       string    `gorm:"size:32;not null" json:"kind"`
	Sort       int       `json:"sort"`
	CanvasJSON string    `gorm:"type:text" json:"canvasJson"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type Chapter struct {
	ID                string     `gorm:"primaryKey;size:36" json:"id"`
	WorkID            string     `gorm:"size:36;index;not null" json:"workId"`
	Idx               int        `gorm:"not null" json:"idx"`
	Title             string     `gorm:"size:200;not null" json:"title"`
	Status            string     `gorm:"size:32;not null" json:"status"`
	Body              string     `gorm:"type:text" json:"body"`
	Source            string     `gorm:"size:32" json:"source"`
	NeedsSplit        bool       `json:"needsSplit"`
	Summary           string     `gorm:"type:text" json:"summary"`
	Postprocess       string     `gorm:"size:32" json:"postprocess"`
	ScenesFingerprint string     `gorm:"size:128" json:"scenesFingerprint"` // 上次写入正文时的场景链指纹；空=未按场景锚定
	ConfirmedAt       *time.Time `json:"confirmedAt,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

type Character struct {
	ID           string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID       string    `gorm:"size:36;index;not null" json:"workId"`
	Name         string    `gorm:"size:80;not null" json:"name"`
	Role         string    `gorm:"size:80" json:"role"`
	Bio          string    `gorm:"type:text" json:"bio"`
	FrozenJSON   string    `gorm:"type:text" json:"frozenJson"`
	PortraitHint string    `gorm:"size:200" json:"portraitHint"`
	Source       string    `gorm:"size:32" json:"source"`
	Status       string    `gorm:"size:32" json:"status"`
	NeedsReview  bool      `json:"needsReview"`
	AliasesJSON  string    `gorm:"type:text" json:"aliasesJson"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type Relation struct {
	Stages    []StateLedger `gorm:"-" json:"stages,omitempty"`
	ID        string        `gorm:"primaryKey;size:36" json:"id"`
	WorkID    string        `gorm:"size:36;index;not null" json:"workId"`
	FromID    string        `gorm:"size:36;index;not null" json:"fromId"`
	ToID      string        `gorm:"size:36;index;not null" json:"toId"`
	Kind      string        `gorm:"size:80;not null" json:"kind"`
	Note      string        `gorm:"type:text" json:"note"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

type AgentThread struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID    string    `gorm:"size:36;index;not null" json:"workId"`
	ChapterID string    `gorm:"size:36" json:"chapterId"`
	CreatedAt time.Time `json:"createdAt"`
}

type ChapterVersion struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	ChapterID string    `gorm:"size:36;index;not null" json:"chapterId"`
	WorkID    string    `gorm:"size:36;index;not null" json:"workId"`
	Body      string    `gorm:"type:text" json:"body"`
	Title     string    `gorm:"size:200" json:"title"`
	Source    string    `gorm:"size:32" json:"source"`
	CreatedAt time.Time `json:"createdAt"`
}

type Appearance struct {
	ID          string `gorm:"primaryKey;size:36" json:"id"`
	WorkID      string `gorm:"size:36;index;not null" json:"workId"`
	ChapterID   string `gorm:"size:36;index;not null" json:"chapterId"`
	CharacterID string `gorm:"size:36;index;not null" json:"characterId"`
	Count       int    `json:"count"`
	Offset      int    `json:"offset"`
}

type ImportJob struct {
	ID             string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID         string    `gorm:"size:36;index;not null" json:"workId"`
	Status         string    `gorm:"size:32;not null" json:"status"`
	Step           string    `gorm:"size:32" json:"step"`
	Text           string    `gorm:"type:text" json:"-"`
	PartsJSON      string    `gorm:"type:text" json:"-"`
	ChapterIDsJSON string    `gorm:"type:text" json:"-"`
	CharIDsJSON    string    `gorm:"type:text" json:"-"`
	DoneParts      int       `json:"doneParts"`
	TotalParts     int       `json:"totalParts"`
	StartIdx       int       `json:"startIdx"`
	NameCount      int       `json:"nameCount"`
	Heuristic      bool      `json:"heuristic"`
	Note           string    `gorm:"type:text" json:"note"`
	Err            string    `gorm:"column:error;type:text" json:"error,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type Location struct {
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID      string    `gorm:"size:36;index;not null" json:"workId"`
	Name        string    `gorm:"size:80;not null" json:"name"`
	AliasesJSON string    `gorm:"type:text" json:"aliasesJson"`
	CreatedAt   time.Time `json:"createdAt"`
}

type StoryTime struct {
	Mode   string `json:"mode"`
	Raw    string `json:"raw"`
	Clock  string `json:"clock"`
	Start  *int64 `json:"start"`
	End    *int64 `json:"end"`
	Anchor string `json:"anchor"`
	Delta  int64  `json:"delta"`
}

type StoryEvidence struct {
	Start int    `json:"start"`
	Quote string `json:"quote"`
	Hash  string `json:"hash"`
}

type StoryFact struct {
	CharacterID string `json:"characterId"`
	Field       string `json:"field"`
	Subject     string `json:"subject"`
	Value       string `json:"value"`
}

type StoryDetail struct {
	Mentions   []string       `json:"mentions,omitempty"`
	Facts      []StoryFact    `json:"facts,omitempty"`
	Time       StoryTime      `json:"time"`
	Line       string         `json:"line"`
	Cross      []string       `json:"cross"`
	Place      string         `json:"place"`
	Cause      string         `json:"cause"`
	Result     string         `json:"result"`
	Evidence   *StoryEvidence `json:"evidence,omitempty"`
	Matches    []string       `json:"matches"`
	MatchState string         `json:"matchState"`
}

type TimelineChange struct {
	Sequence   int64 `gorm:"default:0;index"`
	ResultHash string
	UndoOf     string
	Label      string
	WorkID     string `gorm:"primaryKey"`
	RequestID  string `gorm:"primaryKey"`
	Digest     string
	EventID    string
	Before     string
	After      string
	CreatedAt  time.Time
}

type Event struct {
	OriginKey    string      `gorm:"default:''" json:"originKey,omitempty"`
	NarrativeOrd int         `gorm:"default:0" json:"ord"`
	Story        StoryDetail `gorm:"serializer:json;type:text" json:"story"`
	ID           string      `gorm:"primaryKey;size:36" json:"id"`
	WorkID       string      `gorm:"size:36;index;not null" json:"workId"`
	ChapterID    string      `gorm:"size:36;index;not null" json:"chapterId"`
	Idx          int         `json:"idx"`
	Title        string      `gorm:"size:200;not null" json:"title"`
	Summary      string      `gorm:"type:text" json:"summary"`
	LocationID   string      `gorm:"size:36" json:"locationId"`
	Source       string      `gorm:"size:32" json:"source"`
	CreatedAt    time.Time   `json:"createdAt"`
	UpdatedAt    time.Time   `json:"updatedAt"`
}

type EventCharacter struct {
	EventID     string `gorm:"primaryKey;size:36" json:"eventId"`
	CharacterID string `gorm:"primaryKey;size:36" json:"characterId"`
}

type StateLedger struct {
	Note        string    `gorm:"type:text" json:"note,omitempty"`
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID      string    `gorm:"size:36;index;not null" json:"workId"`
	CharacterID string    `gorm:"size:36;index" json:"characterId"`
	RelationID  string    `gorm:"size:36" json:"relationId"`
	ChapterID   string    `gorm:"size:36;index" json:"chapterId"`
	Field       string    `gorm:"size:64;not null" json:"field"`
	Value       string    `gorm:"type:text;not null" json:"value"`
	FromChapter int       `json:"fromChapter"`
	Source      string    `gorm:"size:32" json:"source"`
	Status      string    `gorm:"size:32" json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

type ThreadPoint struct {
	Kind      string `json:"kind"`
	ChapterID string `json:"chapterId"`
	EventID   string `json:"eventId,omitempty"`
	Note      string `json:"note,omitempty"`
	Inactive  bool   `json:"inactive,omitempty"`
}

type NarrativeThread struct {
	PlantID        string        `json:"plantId"`
	DueID          string        `json:"dueId"`
	Points         []ThreadPoint `gorm:"serializer:json;type:text" json:"points"`
	Version        int           `gorm:"default:0" json:"version"`
	ID             string        `gorm:"primaryKey;size:36" json:"id"`
	WorkID         string        `gorm:"size:36;index;not null" json:"workId"`
	Title          string        `gorm:"size:200;not null" json:"title"`
	Kind           string        `gorm:"size:32" json:"kind"`
	PlantedChapter int           `json:"plantedChapter"`
	DueChapter     int           `json:"dueChapter"`
	Status         string        `gorm:"size:32" json:"status"`
	CreatedAt      time.Time     `json:"createdAt"`
}

// ChapterOutline 章纲：作者意图，与正文解耦；写第 N 章时可注入。
// Beat=一句话钩子；Theme=本章主题；Synopsis=完整提纲（流程/分场/写作思路）。
type ChapterOutline struct {
	ID            string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID        string    `gorm:"size:36;index;not null" json:"workId"`
	ChapterID     string    `gorm:"size:36;index" json:"chapterId"`
	Idx           int       `gorm:"not null;index" json:"idx"`
	Title         string    `gorm:"size:200" json:"title"`
	Beat          string    `gorm:"type:text" json:"beat"`      // 兼容摘要：条目用「 → 」拼接
	BeatsJSON     string    `gorm:"type:text" json:"beatsJson"` // 钩子条目 []string
	Theme         string    `gorm:"type:text" json:"theme"`
	Synopsis      string    `gorm:"type:text" json:"synopsis"`
	CastJSON      string    `gorm:"type:text" json:"castJson"`
	PlacesJSON    string    `gorm:"type:text" json:"placesJson"`
	ThreadIDsJSON string    `gorm:"type:text" json:"threadIdsJson"`
	Forbid        string    `gorm:"type:text" json:"forbid"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// SceneUnit 章内场景单元（L3）：有序主轴 = 正文生成顺序；与章纲/正文解耦。
// Summary 为主控文槽；改场景不自动改正文。
type SceneUnit struct {
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID      string    `gorm:"size:36;index;not null" json:"workId"`
	ChapterID   string    `gorm:"size:36;index;not null" json:"chapterId"`
	Ord         int       `gorm:"not null;index" json:"ord"`
	Title       string    `gorm:"size:80;not null" json:"title"`
	Summary     string    `gorm:"type:text" json:"summary"`
	Beat        string    `gorm:"size:200" json:"beat"`
	Tension     int       `json:"tension"` // 1–5，0 表示未设
	TagsJSON    string    `gorm:"type:text" json:"tagsJson"`
	CastJSON    string    `gorm:"type:text" json:"castJson"`
	PlacesJSON  string    `gorm:"type:text" json:"placesJson"`
	TargetWords int       `json:"targetWords"`                    // 0=未设，起草时按章目标均分
	Status      string    `gorm:"size:32;not null" json:"status"` // draft | ready | locked
	BodyStart   int       `json:"bodyStart"`                      // 正文 rune 起点；与 BodyEnd 同时 >0 或 End>Start 表示有效
	BodyEnd     int       `json:"bodyEnd"`                        // 正文 rune 终点（不含）
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type PendingProposal struct {
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID      string    `gorm:"size:36;index;not null" json:"workId"`
	ChapterID   string    `gorm:"size:36" json:"chapterId"`
	Kind        string    `gorm:"size:32;not null" json:"kind"`
	PayloadJSON string    `gorm:"type:text" json:"payloadJson"`
	Status      string    `gorm:"size:32;not null" json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

type GenerationDraft struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	ThreadID  string    `gorm:"size:36;index;not null" json:"threadId"`
	WorkID    string    `gorm:"size:36;index;not null" json:"workId"`
	ChapterID string    `gorm:"size:36;index" json:"chapterId"`
	SceneID   string    `gorm:"size:36;index" json:"sceneId"` // 非空=按场草稿，采纳时拼入 bodyRange
	Content   string    `gorm:"type:text" json:"content"`
	Status    string    `gorm:"size:32;not null" json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

// WorkSnapshot 作品级命名保存点：冻结当时各章标题与正文（不含画布/关系图 diff）。
type WorkSnapshot struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	WorkID    string    `gorm:"size:36;index;not null" json:"workId"`
	Label     string    `gorm:"size:120;not null" json:"label"`
	Note      string    `gorm:"type:text" json:"note"`
	CreatedAt time.Time `json:"createdAt"`
}

type WorkSnapshotChapter struct {
	ID         string `gorm:"primaryKey;size:36" json:"id"`
	SnapshotID string `gorm:"size:36;index;not null" json:"snapshotId"`
	ChapterID  string `gorm:"size:36;index;not null" json:"chapterId"`
	Idx        int    `json:"idx"`
	Title      string `gorm:"size:200" json:"title"`
	Status     string `gorm:"size:32" json:"status"`
	Body       string `gorm:"type:text" json:"body"`
}

// RelationStageSource binds evidence to a particular ledger version.
type RelationStageSource struct {
	ID        string `gorm:"primaryKey;size:36"`
	WorkID    string `gorm:"uniqueIndex:idx_stage_event;not null"`
	LedgerID  string `gorm:"uniqueIndex:idx_stage_event;not null"`
	EventID   string `gorm:"uniqueIndex:idx_stage_event;not null;index"`
	Note      string
	CreatedAt time.Time
}
type CanvasChange struct {
	ID             string `gorm:"primaryKey;size:36"`
	WorkID         string `gorm:"uniqueIndex:idx_canvas_request;not null"`
	RequestID      string `gorm:"uniqueIndex:idx_canvas_request;not null"`
	RequestDigest  string
	Kind           string
	TargetIDs      string
	Before         string
	After          string
	ResultVersions string
	CreatedAt      time.Time
}

type EventPresentation struct {
	ID          string    `gorm:"primaryKey" json:"id"`
	WorkID      string    `gorm:"uniqueIndex:ux_presentation;index:ix_presentation" json:"-"`
	EventID     string    `gorm:"uniqueIndex:ux_presentation;index" json:"eventId,omitempty"`
	SceneID     string    `gorm:"uniqueIndex:ux_presentation;index:ix_presentation" json:"sceneId"`
	Role        string    `gorm:"uniqueIndex:ux_presentation" json:"role"`
	Ord         int       `gorm:"index:ix_presentation" json:"ord"`
	ReaderLabel string    `json:"readerLabel"`
	CreatedAt   time.Time `json:"-"`
}
type SceneBinding struct {
	ID                                      string `gorm:"primaryKey"`
	WorkID                                  string `gorm:"uniqueIndex:ux_binding"`
	SceneID                                 string `gorm:"uniqueIndex:ux_binding"`
	ChapterID                               string `gorm:"index"`
	BodyDigest, QuoteDigest, Prefix, Suffix string
	CreatedAt                               time.Time
}
type EventCause struct {
	ID          string    `gorm:"primaryKey" json:"id"`
	WorkID      string    `gorm:"uniqueIndex:ux_cause" json:"-"`
	FromEventID string    `gorm:"uniqueIndex:ux_cause;index" json:"fromId"`
	ToEventID   string    `gorm:"uniqueIndex:ux_cause;index" json:"toId"`
	Kind        string    `json:"kind"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"-"`
}
type SceneRelationTurn struct {
	ID                                            string `gorm:"primaryKey"`
	WorkID                                        string `gorm:"index"`
	RelationID                                    string `gorm:"index"`
	SceneID                                       string `gorm:"index"`
	Kind, Note, SourceEventID, Status, ReplacesID string
	CreatedAt                                     time.Time
}

type CanvasPreview struct {
	ID                                         string `gorm:"primaryKey"`
	WorkID                                     string `gorm:"index:ix_canvas_owner"`
	Owner                                      string `gorm:"index:ix_canvas_owner"`
	SceneID                                    string `gorm:"index:ix_canvas_owner"`
	BaseVersions, InputDigest, Payload, Status string
	ExpiresAt                                  time.Time `gorm:"index"`
	CreatedAt                                  time.Time
}
type CanvasReview struct {
	ID            string    `gorm:"primaryKey" json:"id"`
	WorkID        string    `gorm:"uniqueIndex:ux_canvas_review" json:"-"`
	SourceKey     string    `gorm:"uniqueIndex:ux_canvas_review" json:"sceneId"`
	TargetKey     string    `gorm:"uniqueIndex:ux_canvas_review" json:"target"`
	SourceVersion string    `gorm:"uniqueIndex:ux_canvas_review" json:"-"`
	TargetVersion string    `gorm:"uniqueIndex:ux_canvas_review" json:"-"`
	Reason        string    `json:"reason"`
	Decision      string    `json:"decision"`
	ChangeID      string    `gorm:"index" json:"changeId"`
	CreatedAt     time.Time `json:"-"`
}
