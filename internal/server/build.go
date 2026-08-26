package server

import (
	"github.com/4ltena/projstat/internal/board"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
)

// Build is kept as the entry point `projstat classify` already uses. The
// implementation lives in board so the TUI can call it without importing the
// HTTP server.
func Build(cfg config.Config, root string, nowUnix int64) []model.Project {
	return board.Build(cfg, root, nowUnix)
}
