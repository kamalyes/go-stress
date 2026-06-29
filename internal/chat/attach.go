/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:30:00
 * @FilePath: \go-stress\chat\attach.go
 * @Description: 终端图片附件：输入里的 @路径 若是图片就转成 data URL 交给多模态模型
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// maxAttachImages 单轮最多附加几张图
	maxAttachImages = 4
	// maxAttachBytes 单张图片上限
	maxAttachBytes = 8 << 20
)

// imageRefPattern 匹配 @路径，路径里不能有空格
var imageRefPattern = regexp.MustCompile(`@([^\s@]+)`)

// imageExtMIME 支持直接附加的图片类型
var imageExtMIME = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
}

// collectImages 从输入文本里挑出 @图片路径并转成 data URL
//
// 只处理扩展名在白名单里的文件；读不到或超限时返回一句提示，
// 由调用方决定怎么展示，避免静默失败让用户以为图传上去了
func collectImages(input string) (images []string, notes []string) {
	matches := imageRefPattern.FindAllStringSubmatch(input, -1)
	if len(matches) == 0 {
		return nil, nil
	}

	seen := make(map[string]bool)
	for _, match := range matches {
		if len(images) >= maxAttachImages {
			notes = append(notes, fmt.Sprintf("最多附加 %d 张图片，其余已忽略", maxAttachImages))
			break
		}
		path := strings.TrimSpace(match[1])
		if path == "" || seen[path] {
			continue
		}
		mimeType, ok := imageExtMIME[strings.ToLower(filepath.Ext(path))]
		if !ok {
			continue
		}
		seen[path] = true

		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			notes = append(notes, "读不到图片 "+path)
			continue
		}
		if info.Size() > maxAttachBytes {
			notes = append(notes, fmt.Sprintf("%s 超过 %d MB，未附加", path, maxAttachBytes>>20))
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			notes = append(notes, "读取失败 "+path)
			continue
		}
		images = append(images, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(data))
	}
	return images, notes
}
