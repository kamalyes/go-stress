/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:56:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:22:00
 * @FilePath: \go-stress\internal\mcp\browser\tools_script.go
 * @Description: 浏览器页面内执行的脚本模板
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// browserElementExpression 生成定位表达式：selector 优先，其次 data-gs-ref
func browserElementExpression(ref int, selector string) (string, error) {
	if trimmed := strings.TrimSpace(selector); trimmed != "" {
		encoded, err := json.Marshal(trimmed)
		if err != nil {
			return "", fmt.Errorf("选择器序列化失败: %w", err)
		}
		return "document.querySelector(" + string(encoded) + ")", nil
	}
	if ref <= 0 {
		return "", errors.New("需要提供 ref（来自 browser_snapshot）或 selector")
	}
	return fmt.Sprintf("document.querySelector('[data-gs-ref=\"%d\"]')", ref), nil
}

// browserSnapshotTemplate 页面快照脚本：标记可交互元素并返回正文
const browserSnapshotTemplate = `(() => {
  const maxElements = %d;
  const maxText = %d;
  document.querySelectorAll('[data-gs-ref]').forEach((node) => node.removeAttribute('data-gs-ref'));
  const selector = 'a[href],button,input,select,textarea,[role="button"],[role="link"],[role="tab"],[role="menuitem"],[contenteditable="true"],[onclick]';
  const elements = [];
  let index = 0;
  for (const el of Array.from(document.querySelectorAll(selector))) {
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) continue;
    const style = window.getComputedStyle(el);
    if (style.visibility === 'hidden' || style.display === 'none' || style.opacity === '0') continue;
    index += 1;
    el.setAttribute('data-gs-ref', String(index));
    const tag = el.tagName.toLowerCase();
    const raw = el.innerText || el.value || el.getAttribute('aria-label') || el.getAttribute('placeholder') || el.getAttribute('title') || el.getAttribute('alt') || '';
    elements.push({
      ref: index,
      tag: tag,
      type: (el.getAttribute('type') || '').toLowerCase(),
      name: el.getAttribute('name') || '',
      id: el.id || '',
      label: String(raw).replace(/\s+/g, ' ').trim().slice(0, 120),
      href: tag === 'a' ? el.href : ''
    });
    if (elements.length >= maxElements) break;
  }
  const body = document.body ? document.body.innerText : '';
  return {
    title: document.title,
    url: location.href,
    text: String(body).replace(/\n{3,}/g, '\n\n').slice(0, maxText),
    elements: elements
  };
})()`

// browserClickTemplate 点击脚本
const browserClickTemplate = `(() => {
  const el = %s;
  if (!el) return { ok: false, error: '未找到目标元素，请先 browser_snapshot 获取 ref' };
  el.scrollIntoView({ block: 'center', inline: 'center' });
  try { el.focus({ preventScroll: true }); } catch (err) {}
  const rect = el.getBoundingClientRect();
  if (window.__gsOverlay) {
    window.__gsOverlay.click(rect.left + rect.width / 2, rect.top + rect.height / 2);
  }
  el.click();
  return { ok: true, tag: el.tagName.toLowerCase(), label: String(el.innerText || el.value || '').replace(/\s+/g, ' ').trim().slice(0, 80) };
})()`

// browserTypeTemplate 输入脚本：走原生 setter 并派发事件，兼容 React 受控组件
const browserTypeTemplate = `(() => {
  const el = %s;
  if (!el) return { ok: false, error: '未找到目标元素，请先 browser_snapshot 获取 ref' };
  const text = %s;
  el.scrollIntoView({ block: 'center', inline: 'center' });
  try { el.focus(); } catch (err) {}
  if (window.__gsOverlay) {
    window.__gsOverlay.focus(el.getBoundingClientRect(), '输入：' + String(text).slice(0, 24));
  }
  if (el.isContentEditable) {
    el.textContent = text;
  } else {
    const proto = Object.getPrototypeOf(el);
    const descriptor = Object.getOwnPropertyDescriptor(proto, 'value');
    if (descriptor && descriptor.set) { descriptor.set.call(el, text); } else { el.value = text; }
  }
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  if (%t) {
    const form = el.form;
    if (form && typeof form.requestSubmit === 'function') { form.requestSubmit(); }
    else if (form) { form.submit(); }
    else { el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true })); }
  }
  return { ok: true, submitted: %t, value: String(el.value || el.textContent || '').slice(0, 200) };
})()`
