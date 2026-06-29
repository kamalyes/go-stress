/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\protocol\socket_frame.go
 * @Description: Socket 响应分帧：数据报、首段数据、分隔符、长度头与固定长度
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"time"
)

// readResponse 按分帧规则读一条完整响应，同时返回收到首字节的时刻
func (c *SocketClient) readResponse(network string) ([]byte, time.Time, error) {
	limit := c.sock.MaxResponseSize
	if limit <= 0 {
		limit = defaultSocketMaxResponse
	}
	if network == "udp" {
		return c.readDatagram(limit)
	}
	r := c.reader
	// 先等首字节：它把「服务端处理 + 网络往返」和「传输剩余字节」分开
	if _, err := r.Peek(1); err != nil {
		return nil, time.Time{}, err
	}
	first := time.Now()
	var body []byte
	var err error
	switch {
	case c.sock.Delimiter != "":
		body, err = c.readUntilDelimiter(limit)
	case c.sock.LengthPrefix > 0:
		body, err = c.readLengthPrefixed(limit)
	case c.sock.ReadBytes > 0:
		if c.sock.ReadBytes > limit {
			return nil, first, fmt.Errorf("read_bytes %d 超过 max_response_size %d", c.sock.ReadBytes, limit)
		}
		body = make([]byte, c.sock.ReadBytes)
		_, err = io.ReadFull(r, body)
	default:
		// 没配分帧：取当前已到达的一段
		body = make([]byte, min(r.Buffered(), limit))
		_, err = io.ReadFull(r, body)
	}
	return body, first, err
}

// readDatagram 读一个 UDP 数据报；缓冲多留一个字节，用来发现超过上限被截断的报文
func (c *SocketClient) readDatagram(limit int) ([]byte, time.Time, error) {
	buf := make([]byte, limit+1)
	n, err := c.conn.Read(buf)
	first := time.Now()
	if err != nil {
		return nil, first, err
	}
	if n > limit {
		return nil, first, fmt.Errorf("数据报超过 max_response_size %d 字节", limit)
	}
	return buf[:n], first, nil
}

// readUntilDelimiter 读到分隔符为止，返回的内容不含分隔符；多读的字节留在缓冲里给下一次请求
func (c *SocketClient) readUntilDelimiter(limit int) ([]byte, error) {
	delim, err := c.sock.Decode(c.sock.Delimiter)
	if err != nil {
		return nil, err
	}
	last := delim[len(delim)-1]
	var buf []byte
	for {
		chunk, err := c.reader.ReadSlice(last)
		buf = append(buf, chunk...)
		if len(buf)-len(delim) > limit {
			return nil, fmt.Errorf("超过 max_response_size %d 字节仍未读到分隔符", limit)
		}
		switch {
		case err == nil:
			if bytes.HasSuffix(buf, delim) {
				return buf[:len(buf)-len(delim)], nil
			}
		case err == bufio.ErrBufferFull:
			// 一行超过读缓冲：继续读
		default:
			return nil, err
		}
	}
}

// readLengthPrefixed 先读大端长度头，再读整帧
func (c *SocketClient) readLengthPrefixed(limit int) ([]byte, error) {
	head := make([]byte, c.sock.LengthPrefix)
	if _, err := io.ReadFull(c.reader, head); err != nil {
		return nil, err
	}
	n := getLength(head)
	if n > limit {
		return nil, fmt.Errorf("长度头声明 %d 字节，超过 max_response_size %d", n, limit)
	}
	body := make([]byte, n)
	_, err := io.ReadFull(c.reader, body)
	return body, err
}

func putLength(dst []byte, n int) {
	for i := len(dst) - 1; i >= 0; i-- {
		dst[i] = byte(n)
		n >>= 8
	}
}

func getLength(src []byte) int {
	n := 0
	for _, b := range src {
		n = n<<8 | int(b)
	}
	return n
}
