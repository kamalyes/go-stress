package web

import (
	"io/fs"
	"net/http"
	"strings"
)

// RedirectConsole keeps query parameters when normalizing the console entry.
func RedirectConsole(w http.ResponseWriter, r *http.Request) {
	target := "/distributed/"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// ConsoleHandler 托管 web/dist 构建产物
//
// 命中真实文件时直接下发，带内容哈希的 assets 长缓存；
// 其余路径（/distributed/tasks/xxx 这类前端路由）回退到 index.html，
// 保证刷新详情页不会 404
// [EN] Serves the built console SPA with long-lived hashed assets and index.html fallback.
func ConsoleHandler() http.Handler {
	dist := Dist()
	if dist == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "控制台产物缺失：请先在 web/ 下执行 pnpm build", http.StatusNotFound)
		})
	}

	fileServer := http.StripPrefix("/distributed/", http.FileServer(http.FS(dist)))
	index, readErr := fs.ReadFile(dist, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		rel := strings.TrimPrefix(r.URL.Path, "/distributed/")
		if rel != "" && rel != "index.html" {
			if info, err := fs.Stat(dist, rel); err == nil && !info.IsDir() {
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(rel, "assets/") || strings.HasPrefix(rel, "icons/") {
				http.NotFound(w, r)
				return
			}
		}

		if readErr != nil {
			http.Error(w, "控制台入口缺失：请先在 web/ 下执行 pnpm build", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if r.Method == http.MethodGet {
			_, _ = w.Write(index)
		}
	})
}
