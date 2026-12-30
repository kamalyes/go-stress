package assistant

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 进行中的请求只共享最终正文，不共享流或客户端响应对象。
type reportFlight struct {
	done chan struct{}
	text string
}

type reportCache struct {
	Path    string
	Version string
}

type savedReport struct {
	Version string `json:"version"`
	Text    string `json:"text"`
}

// 缓存位于助手的私有目录，不能从公开的 /runs/ 静态路由下载。
// 只跟踪 MCP 使用的两份数据文件，不因重新生成 HTML 或样式而失效。
func (s *Service) reportCache(run string) (reportCache, bool) {
	dir, err := filepath.Abs(filepath.Join(s.tools.RunsDir(), run))
	if err != nil {
		return reportCache{}, false
	}
	version := "v1"
	for _, file := range []string{"report.json", "manifest.json"} {
		info, err := os.Stat(filepath.Join(dir, file))
		if file == "manifest.json" && os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return reportCache{}, false
		}
		version += fmt.Sprintf(":%d:%d", info.Size(), info.ModTime().UnixNano())
	}
	path := filepath.Join(s.sessions.Dir(), "report-summaries", fmt.Sprintf("%x.json", sha256.Sum256([]byte(dir))))
	return reportCache{path, version}, true
}

func (c reportCache) read() string {
	data, err := os.ReadFile(c.Path)
	var saved savedReport
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Version != c.Version {
		return ""
	}
	return strings.TrimSpace(saved.Text)
}

func (c reportCache) save(text string) error {
	dir := filepath.Dir(c.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".review-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(savedReport{Version: c.Version, Text: text})
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), c.Path)
}
