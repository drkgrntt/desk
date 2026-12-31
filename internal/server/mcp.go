package server

import (
	"context"
	"time"

	"github.com/drkgrntt/appkit/mcpauth"
	"github.com/gofiber/fiber/v2"

	"desk/internal/apitokens"
	"desk/internal/mcp"
	"desk/internal/orgctx"
	"desk/internal/server/deps"
	"desk/internal/server/middleware"
)

// mountMCP adds the MCP endpoint. It is outside the session middleware, so
// every check happens here, before the protocol handler sees the request.
func mountMCP(app *fiber.App, d deps.Deps, baseURL string) {
	handler := mcp.NewHandler(mcp.Config{DB: d.DB, Location: d.Location, Now: d.Now})
	// The Origin check, bad-token limit and bearer check are appkit's mcpauth.
	serve := mcpauth.New(mcpauth.Config{
		BaseURL: baseURL,
		Now:     d.Now,
		Handler: handler,
		Authenticate: func(ctx context.Context, secret string, now time.Time) (mcpauth.Scope, error) {
			token, err := apitokens.Authenticate(ctx, d.DB, secret, now)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) context.Context {
				return mcp.WithWrite(orgctx.With(ctx, token.OrgID), token.CanWrite)
			}, nil
		},
	})
	app.Get(middleware.MCPPath, serve)
	app.Post(middleware.MCPPath, serve)
	app.Delete(middleware.MCPPath, serve)
}
