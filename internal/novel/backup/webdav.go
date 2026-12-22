package backup

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// WebDAVClient is the narrow interface for backup upload/download.
// No network implementation is bundled in this batch: inject one at assembly.
type WebDAVClient interface {
	Get(ctx context.Context, fileURL, user, password string) (string, error)
	Put(ctx context.Context, fileURL, user, password, body string) error
}

// Config describes one WebDAV target (password is never serialized to JSON).
type Config struct {
	URL      string
	User     string
	Password string
}

func (c Config) Valid() bool {
	u, err := url.Parse(c.URL)
	return err == nil && u.IsAbs() && (u.Scheme == "http" || u.Scheme == "https")
}

func (c Config) ProgressURL() string { return ProgressURLFor(c.URL) }
func (c Config) BackupURL() string   { return c.URL + ".bak" }

// AuthHeader builds the Basic auth header when credentials are present.
func (c Config) AuthHeader() string {
	if c.User == "" && c.Password == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(c.User+":"+c.Password))
}

type ErrorKind string

const (
	ErrNotConfigured ErrorKind = "notConfigured"
	ErrUnauthorized  ErrorKind = "unauthorized"
	ErrNotFound      ErrorKind = "notFound"
	ErrTimeout       ErrorKind = "timeout"
	ErrUnreachable   ErrorKind = "unreachable"
	ErrUnsupported   ErrorKind = "unsupported"
	ErrServer        ErrorKind = "server"
	ErrBadResponse   ErrorKind = "badResponse"
	ErrUnknown       ErrorKind = "unknown"
)

func (k ErrorKind) Message() string {
	switch k {
	case ErrNotConfigured:
		return "还没配置 WebDAV 地址"
	case ErrUnauthorized:
		return "账号或密码不对"
	case ErrNotFound:
		return "路径不存在"
	case ErrTimeout:
		return "连接超时"
	case ErrUnreachable:
		return "连不上服务器"
	case ErrUnsupported:
		return "服务器不支持这个操作"
	case ErrServer:
		return "服务器出错了"
	case ErrBadResponse:
		return "服务器返回了意外的响应"
	}
	return "同步失败"
}

func (k ErrorKind) Hint() string {
	switch k {
	case ErrNotConfigured:
		return "在备份页填入完整的 http(s) 地址"
	case ErrUnauthorized:
		return "检查用户名与密码；部分网盘要用「应用专用密码」"
	case ErrNotFound:
		return "确认地址指向一个已存在的目录；有的网盘要先手动建目录"
	case ErrTimeout:
		return "网络慢或服务器无响应，稍后重试"
	case ErrUnreachable:
		return "检查网络、代理与证书；地址要能直接在浏览器打开"
	case ErrUnsupported:
		return "换一个支持 PUT/GET 的 WebDAV 目录，或改用本地备份"
	case ErrServer:
		return "多半是临时故障，稍后重试；反复失败请换服务"
	case ErrBadResponse:
		return "确认地址指向的是文件而不是网页目录"
	}
	return "看应用日志里的完整错误再判断"
}

type WebDAVError struct {
	Kind       ErrorKind
	StatusCode int
	Detail     string
}

func (e *WebDAVError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("%s（HTTP %d · %s）", e.Kind.Message(), e.StatusCode, e.Kind.Hint())
	}
	return e.Kind.Message() + "（" + e.Kind.Hint() + "）"
}

func ErrorKindFromStatus(status int) ErrorKind {
	switch {
	case status == 401 || status == 403:
		return ErrUnauthorized
	case status == 404:
		return ErrNotFound
	case status == 405 || status == 501:
		return ErrUnsupported
	case status >= 500:
		return ErrServer
	default:
		return ErrBadResponse
	}
}

// UploadMerge GETs the remote document first, merges it into the local superset
// and PUTs the result so one device never wipes another device's progress.
// When the remote is encrypted and cannot be decoded, it returns an explicit
// error instead of silently overwriting (matches AGENTS.md).
func UploadMerge(ctx context.Context, client WebDAVClient, cfg Config, local Document, now time.Time) (Document, error) {
	if client == nil || !cfg.Valid() {
		return Document{}, &WebDAVError{Kind: ErrNotConfigured}
	}
	remoteText, err := client.Get(ctx, cfg.URL, cfg.User, cfg.Password)
	if err != nil {
		var davErr *WebDAVError
		if !errors.As(err, &davErr) || davErr.Kind != ErrNotFound {
			return Document{}, err
		}
		remoteText = ""
	}
	remote := NewDocument()
	remote.Kind = local.Kind
	if strings.TrimSpace(remoteText) != "" {
		remote, err = Decode(remoteText)
		if err != nil {
			return Document{}, fmt.Errorf("远端备份无法合并（可能是加密包）：%w", err)
		}
	}
	merged := MergeDocuments(local, remote, now)
	encoded, err := merged.Encode()
	if err != nil {
		return Document{}, err
	}
	if err := client.Put(ctx, cfg.URL, cfg.User, cfg.Password, encoded); err != nil {
		return Document{}, err
	}
	return merged, nil
}

// ProgressSync merges a progress-only package into the remote -progress file.
func ProgressSync(ctx context.Context, client WebDAVClient, cfg Config, local Document, now time.Time) (Document, error) {
	if client == nil || !cfg.Valid() {
		return Document{}, &WebDAVError{Kind: ErrNotConfigured}
	}
	url := cfg.ProgressURL()
	remoteText, err := client.Get(ctx, url, cfg.User, cfg.Password)
	if err != nil {
		var davErr *WebDAVError
		if !errors.As(err, &davErr) || davErr.Kind != ErrNotFound {
			return Document{}, err
		}
		remoteText = ""
	}
	remote := NewDocument()
	remote.Kind = KindProgress
	if strings.TrimSpace(remoteText) != "" {
		remote, err = Decode(remoteText)
		if err != nil {
			return Document{}, fmt.Errorf("远端进度包无法合并：%w", err)
		}
	}
	merged := MergeDocuments(local.ProgressOnly(), remote, now)
	merged.Kind = KindProgress
	encoded, err := merged.Encode()
	if err != nil {
		return Document{}, err
	}
	if err := client.Put(ctx, url, cfg.User, cfg.Password, encoded); err != nil {
		return Document{}, err
	}
	return merged, nil
}

// MemoryClient is a no-network WebDAVClient for tests and local previews.
type MemoryClient struct {
	Files map[string]string
}

func NewMemoryClient() *MemoryClient { return &MemoryClient{Files: map[string]string{}} }

func (m *MemoryClient) Get(_ context.Context, fileURL, _, _ string) (string, error) {
	body, ok := m.Files[fileURL]
	if !ok {
		return "", &WebDAVError{Kind: ErrNotFound, StatusCode: 404}
	}
	return body, nil
}

func (m *MemoryClient) Put(_ context.Context, fileURL, _, _, body string) error {
	if m.Files == nil {
		m.Files = map[string]string{}
	}
	m.Files[fileURL] = body
	return nil
}
