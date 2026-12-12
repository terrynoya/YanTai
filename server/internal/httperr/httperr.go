package httperr

import (
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

const (
	BadRequestCode     = "BAD_REQUEST"
	NotFoundCode       = "NOT_FOUND"
	UnauthorizedCode   = "UNAUTHORIZED"
	ConflictCode       = "CONFLICT"
	InternalCode       = "INTERNAL"
	SettingFrozen      = "SETTING_FROZEN"
	ChapterConfirmed   = "CHAPTER_CONFIRMED"
	LeaseTaken         = "LEASE_TAKEN"
	LeaseExpired       = "LEASE_EXPIRED"
	CopyrightRequired  = "COPYRIGHT_REQUIRED"
	PromptTooLong      = "PROMPT_TOO_LONG"
	BindChanged        = "BIND_CHANGED"
	GenerationBusy     = "GENERATION_BUSY"
	PostprocessPending = "POSTPROCESS_PENDING"
	ImportResume       = "IMPORT_RESUME"
)

var catalog = map[string]string{
	BadRequestCode:     "请求无效",
	NotFoundCode:       "未找到",
	UnauthorizedCode:   "需要有效的开发令牌",
	ConflictCode:       "操作冲突",
	InternalCode:       "服务暂时不可用",
	SettingFrozen:      "该设定已钉死",
	ChapterConfirmed:   "本章已确认，请先重开修改",
	LeaseTaken:         "作品已在别处打开",
	LeaseExpired:       "作品会话已过期，请刷新",
	CopyrightRequired:  "导入前须确认版权由你自负",
	PromptTooLong:      "提示词超出长度，请减少引用或缩短指令",
	BindChanged:        "生成已中止：引用或章纲在运行中被修改",
	GenerationBusy:     "该作品已有生成任务在进行",
	PostprocessPending: "本章后处理未完成，可重试",
	ImportResume:       "导入可从中断处继续",
}

func Message(code string) string {
	if m, ok := catalog[code]; ok {
		return m
	}
	return "操作失败"
}

type Body struct {
	Error Detail `json:"error"`
}

type Detail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func Write(c *app.RequestContext, status int, code, message string) {
	if message == "" {
		message = Message(code)
	}
	c.JSON(status, Body{Error: Detail{Code: code, Message: message}})
}

func Code(c *app.RequestContext, status int, code string) {
	Write(c, status, code, Message(code))
}

func BadRequest(c *app.RequestContext, message string) {
	Write(c, consts.StatusBadRequest, BadRequestCode, message)
}

func NotFound(c *app.RequestContext, message string) {
	Write(c, consts.StatusNotFound, NotFoundCode, message)
}

func Unauthorized(c *app.RequestContext) {
	Code(c, consts.StatusUnauthorized, UnauthorizedCode)
}

func Conflict(c *app.RequestContext, message string) {
	Write(c, consts.StatusConflict, ConflictCode, message)
}

func Internal(c *app.RequestContext, message string) {
	Write(c, consts.StatusInternalServerError, InternalCode, message)
}
