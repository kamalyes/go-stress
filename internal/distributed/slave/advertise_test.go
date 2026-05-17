/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 20:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 20:10:00
 * @FilePath: \go-stress\distributed\slave\advertise_test.go
 * @Description: Slave 对外注册地址测试：容器端口映射时监听端口与注册端口要分开
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSlaveAdvertisePort(t *testing.T) {
	t.Run("显式对外端口", func(t *testing.T) {
		s, err := NewSlave(&common.SlaveConfig{
			SlaveID:       "slave-a",
			GRPCPort:      9090,
			AdvertisePort: 19090,
		}, logger.NewEmptyLogger())
		require.NoError(t, err)

		// 注册出去的是映射后的端口，监听仍然用容器内的 9090
		assert.Equal(t, int32(19090), s.info.GrpcPort)
		assert.Equal(t, int32(9090), s.config.GRPCPort)
	})

	t.Run("未设置时与监听端口一致", func(t *testing.T) {
		s, err := NewSlave(&common.SlaveConfig{
			SlaveID:  "slave-b",
			GRPCPort: 9090,
		}, logger.NewEmptyLogger())
		require.NoError(t, err)

		assert.Equal(t, int32(9090), s.info.GrpcPort)
	})
}
