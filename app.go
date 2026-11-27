package main

import (
	"context"

	"bilidowner/backend/service"
)

// App 负责应用生命周期，service 作为独立对象一并绑定给前端。
type App struct {
	ctx     context.Context
	service *service.Service
}

// NewApp 创建应用实例。
func NewApp() *App {
	return &App{service: service.New()}
}

// startup 在应用启动时调用。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.service.Startup(ctx)
}

// domReady 在前端资源加载完成后调用。
func (a *App) domReady(_ context.Context) {
}

// beforeClose 在窗口关闭前调用，返回 true 会阻止退出。
func (a *App) beforeClose(_ context.Context) bool {
	return false
}

// shutdown 在应用退出时调用。
func (a *App) shutdown(_ context.Context) {
}
