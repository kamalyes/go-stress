package testcase

import (
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// TestDescribeSourceNotDumpingText 粘贴的原文里带地址也不能把原文写进描述
func TestDescribeSourceNotDumpingText(t *testing.T) {
	pasted := "openapi: 3.0.0\nservers: [{url: \"http://127.0.0.1:18084\"}]"
	assert.Equal(t, "由 Swagger / OpenAPI 导入：粘贴原文（3 个接口）", describeSwaggerSource(pasted, 3))
	assert.Equal(t, "由 Swagger / OpenAPI 导入：https://x.io/openapi.json（3 个接口）", describeSwaggerSource(" https://x.io/openapi.json ", 3))
	assert.Equal(t, "由 Postman Collection 导入：粘贴原文（2 个请求）", describePostmanSource(`{"url":"https://a.b"}`, 2))
}

// TestImportStatusCompletedAndKept 新导入的接口记为已完成；重新导入不覆盖人工改过的状态
func TestImportStatusCompletedAndKept(t *testing.T) {
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	apis := []config.APIConfig{{Name: "login", Method: "POST", Path: "/api/login"}}

	created, _, err := importSwaggerAPIs(defs, apis, "http://x", "shop", "overwrite", nil)
	require.NoError(t, err)
	require.Equal(t, 1, created)
	def := defs.List()[0]
	assert.Equal(t, apidef.DefStatusCompleted, def.Status)

	in := apiConfigToDefInput(apis[0], "http://x", "shop")
	in.Status = apidef.DefStatusDeprecated
	_, err = defs.Update(def.ID, in)
	require.NoError(t, err)

	_, updated, err := importSwaggerAPIs(defs, apis, "http://x", "shop", "overwrite", nil)
	require.NoError(t, err)
	require.Equal(t, 1, updated)
	assert.Equal(t, apidef.DefStatusDeprecated, defs.List()[0].Status)
}
