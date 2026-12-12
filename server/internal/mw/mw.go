package mw

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	"noveleditor/server/internal/httperr"
)

func CORS() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Origin,Content-Type,Authorization,X-Lease-Id")
		if string(c.Method()) == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next(ctx)
	}
}

func DevAuth(token string) app.HandlerFunc {
	want := strings.TrimSpace(token)
	return func(ctx context.Context, c *app.RequestContext) {
		path := string(c.Path())
		if path == "/healthz" || string(c.Method()) == "OPTIONS" {
			c.Next(ctx)
			return
		}
		if want == "" {
			c.Next(ctx)
			return
		}
		h := string(c.GetHeader("Authorization"))
		if !strings.HasPrefix(h, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")) != want {
			httperr.Unauthorized(c)
			c.Abort()
			return
		}
		c.Next(ctx)
	}
}
