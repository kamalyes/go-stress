/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\environment\store_test.go
 * @Description: 全局环境配置存储测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package environment

import (
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnvironmentStoreCRUD(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir, logger.NewEmptyLogger())

	saved, err := store.Save(Environment{
		Name:        "staging",
		Description: " 灰度环境 ",
		Host:        "https://staging.example.com/",
		Headers:     map[string]string{"X-Tenant": "staging", " ": "skip"},
		Variables:   map[string]string{"region": "sh", " ": "skip"},
		Secrets:     map[string]string{"password": "DEMO_PWD"},
	})
	require.NoError(t, err)
	assert.Equal(t, "staging", saved.Name)
	assert.Equal(t, "https://staging.example.com", saved.Host, "结尾斜杠要去掉")
	assert.Equal(t, "灰度环境", saved.Description)
	assert.NotContains(t, saved.Headers, " ")
	assert.NotContains(t, saved.Variables, " ")

	list := store.List()
	require.Len(t, list, 1)
	assert.Equal(t, "staging", list[0].Name)

	// 重新打开文件应能读到刚才的数据
	reloaded := NewStore(dir, logger.NewEmptyLogger())
	got, ok := reloaded.Get("staging")
	require.True(t, ok)
	assert.Equal(t, "https://staging.example.com", got.Host)
	assert.Equal(t, "DEMO_PWD", got.Secrets["password"])

	// 覆盖保存
	_, err = store.Save(Environment{Name: "staging", Host: "http://127.0.0.1:8080"})
	require.NoError(t, err)
	got, ok = store.Get("staging")
	require.True(t, ok)
	assert.Equal(t, "http://127.0.0.1:8080", got.Host)
	assert.Empty(t, got.Variables)

	require.NoError(t, store.Delete("staging"))
	_, ok = store.Get("staging")
	assert.False(t, ok)
	require.Error(t, store.Delete("staging"))
}

func TestEnvironmentStoreValidation(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())

	_, err := store.Save(Environment{Name: "  "})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "环境名称不能为空")

	_, err = store.Save(Environment{Name: "prod/us"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不能包含")

	_, err = store.Save(Environment{Name: "prod", Host: "prod.example.com"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "http://")

	// 中文环境名可用，方便按「测试环境 / 预发环境」命名
	_, err = store.Save(Environment{Name: "测试环境", Host: "http://test.internal"})
	require.NoError(t, err)
}

func TestEnvironmentToConfig(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	_, err := store.Save(Environment{
		Name:      "staging",
		Host:      "https://staging.example.com/",
		Headers:   map[string]string{"X-Tenant": "staging"},
		Variables: map[string]string{"region": "sh"},
		Secrets: map[string]string{
			"password": "DEMO_PWD",
			"legacy":   "${PROCESS_KEY}",
		},
	})
	require.NoError(t, err)

	env, ok := store.Environment("staging")
	require.True(t, ok)
	assert.Equal(t, "https://staging.example.com", env.Host)
	assert.Equal(t, "staging", env.Headers["X-Tenant"])
	assert.Equal(t, "sh", env.Variables["region"])
	assert.Equal(t, `{{env "DEMO_PWD"}}`, env.Variables["password"], "凭证键转成凭证库模板")
	assert.Equal(t, "${PROCESS_KEY}", env.Secrets["legacy"], "${ENV} 继续交给进程环境展开")

	_, ok = store.Environment("missing")
	assert.False(t, ok)
	assert.Equal(t, []string{"staging"}, store.EnvironmentNames())
}
