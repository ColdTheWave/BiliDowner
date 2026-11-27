package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bilidowner/backend/bilibili"
)

// loginTimeout 是申请二维码与轮询的单次超时。
const loginTimeout = 15 * time.Second

// StartLogin 申请一个登录二维码。
func (s *Service) StartLogin() (*bilibili.QRCode, error) {
	ctx, cancel := context.WithTimeout(s.baseContext(), loginTimeout)
	defer cancel()

	return bilibili.GenerateQRCode(ctx, s.client)
}

// LoginResult 是扫码轮询的结果。只有登录成功时 Account 才非空。
type LoginResult struct {
	State   bilibili.LoginState `json:"state"`
	Account *bilibili.Account   `json:"account"`
}

// PollLogin 查询扫码状态；登录成功后落盘凭证与账号信息。
func (s *Service) PollLogin(key string) (*LoginResult, error) {
	if key == "" {
		return nil, errors.New("缺少二维码凭证")
	}

	ctx, cancel := context.WithTimeout(s.baseContext(), loginTimeout)
	defer cancel()

	state, cookie, err := bilibili.PollQRCode(ctx, s.client, key)
	if err != nil {
		return nil, err
	}
	if state != bilibili.LoginSuccess {
		return &LoginResult{State: state}, nil
	}

	// 先用新凭证查一次账号信息，顺便确认凭证确实可用。
	s.client.SetCookie(cookie)
	account, err := bilibili.FetchAccount(ctx, s.client)
	if err != nil {
		return nil, err
	}

	// 直接改内存设置并落盘，不走 SavePreferences，避免界面把登录态覆盖掉。
	prefs := s.updatePreferences(func(current *Preferences) {
		current.Cookie = cookie
		current.Account = *account
	})
	s.syncRequestOptions()
	if err := writePreferences(prefs); err != nil {
		return nil, fmt.Errorf("保存登录凭证失败：%w", err)
	}

	return &LoginResult{State: state, Account: account}, nil
}

// GetAccount 返回已保存的账号信息，未登录时返回 nil。
func (s *Service) GetAccount() *bilibili.Account {
	prefs := s.preferences()
	if prefs.Account.Mid == 0 {
		return nil
	}
	return &prefs.Account
}

// RefreshAccount 用当前凭证重新拉一次账号信息，凭证失效时返回错误。
func (s *Service) RefreshAccount() (*bilibili.Account, error) {
	if s.preferences().Cookie == "" {
		return nil, errors.New("尚未登录")
	}

	ctx, cancel := context.WithTimeout(s.baseContext(), loginTimeout)
	defer cancel()

	account, err := bilibili.FetchAccount(ctx, s.client)
	if err != nil {
		return nil, err
	}

	prefs := s.updatePreferences(func(current *Preferences) {
		current.Account = *account
	})
	if err := writePreferences(prefs); err != nil {
		return nil, err
	}
	return account, nil
}

// Logout 退出登录，清空凭证与账号信息。
func (s *Service) Logout() error {
	prefs := s.updatePreferences(func(current *Preferences) {
		current.Cookie = ""
		current.Account = bilibili.Account{}
	})
	s.client.SetCookie("")
	s.syncRequestOptions()

	return writePreferences(prefs)
}
