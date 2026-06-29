/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\common\errors.go
 * @Description: 服务层公共业务错误映射：把领域失败统一翻译成内部错误码
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import bizerr "github.com/kamalyes/go-stress/internal/server/error"

// Invalid 把领域失败映射成参数错误
//
// [EN] Maps a domain failure onto an invalid-argument business error.
func Invalid(err error) error {
	if err == nil {
		return nil
	}
	return bizerr.ConsoleArgument.Err(bizerr.Args{"message": err.Error()})
}

// Argument 构造带文案的参数错误
//
// [EN] Builds an invalid-argument business error with the given message.
func Argument(message string) error {
	return bizerr.ConsoleArgument.Err(bizerr.Args{"message": message})
}

// NotFound 构造带文案的未找到错误
//
// [EN] Builds a not-found business error with the given message.
func NotFound(message string) error {
	return bizerr.ConsoleNotFound.Err(bizerr.Args{"message": message})
}

// Unauthorized 构造带文案的未认证错误
//
// [EN] Builds an unauthenticated business error with the given message.
func Unauthorized(message string) error {
	return bizerr.ConsoleUnauthorized.Err(bizerr.Args{"message": message})
}

// Internal 构造带文案的内部错误
//
// [EN] Builds an internal business error with the given message.
func Internal(message string) error {
	return bizerr.ConsoleInternal.Err(bizerr.Args{"message": message})
}

// ConversionFailed 领域与 proto 之间转换失败时映射为内部错误
//
// [EN] Maps a domain/proto conversion failure onto an internal business error.
func ConversionFailed(err error) error {
	if err == nil {
		return nil
	}
	return bizerr.InternalError.Wrap(err)
}
