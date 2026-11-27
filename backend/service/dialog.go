package service

import (
	"errors"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Wails 的 macOS 端没有实现 JS 的 alert/confirm（WKWebView 需要宿主实现对应回调），
// 所以 window.confirm 会静默返回 undefined，window.alert 则什么都不做。
// 界面上需要弹窗的地方统一走这两个方法，用系统原生对话框。

// Confirm 弹出原生确认框，返回用户是否点了确认。
func (s *Service) Confirm(title, message string) (bool, error) {
	if s.ctx == nil {
		return false, errors.New("应用尚未就绪")
	}

	answer, err := runtime.MessageDialog(s.ctx, runtime.MessageDialogOptions{
		Type:    runtime.QuestionDialog,
		Title:   title,
		Message: message,
		Buttons: []string{"取消", "确定"},
	})
	if err != nil {
		return false, err
	}
	return answer == "确定", nil
}

// Notify 弹出原生提示框，用于展示用户需要知道的错误。
func (s *Service) Notify(title, message string) error {
	if s.ctx == nil {
		return errors.New("应用尚未就绪")
	}

	_, err := runtime.MessageDialog(s.ctx, runtime.MessageDialogOptions{
		Type:    runtime.WarningDialog,
		Title:   title,
		Message: message,
		Buttons: []string{"知道了"},
	})
	return err
}
