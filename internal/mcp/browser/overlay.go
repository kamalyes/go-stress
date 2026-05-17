/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 23:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 23:10:00
 * @FilePath: \go-stress\mcp\browser_overlay.go
 * @Description: 页面内操作光标：截图/推流看不到系统光标，这层负责标出落点与输入内容
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import "context"

// browserOverlayScript 注入「假光标 + 点击涟漪 + 输入高亮」
//
// 文字都走 pseudo-element 的 content，避免进入 innerText 污染页面快照；
// 元素统一带 data-gs-overlay，且不匹配快照选择器
const browserOverlayScript = `(() => {
  if (window.__gsOverlayReady) {
    return true;
  }
  const style = document.createElement('style');
  style.setAttribute('data-gs-overlay', '1');
  style.textContent = [
    '#gs-cursor{position:fixed;left:0;top:0;z-index:2147483647;width:18px;height:18px;pointer-events:none;display:none;filter:drop-shadow(0 1px 2px rgba(0,0,0,.6));transform:translate(-100px,-100px);transition:transform 90ms ease-out}',
    '#gs-cursor::before{content:"";position:absolute;inset:0;background:#fff;clip-path:polygon(0 0,100% 62%,56% 62%,72% 100%,56% 100%,40% 64%,0 82%)}',
    '#gs-ripple{position:fixed;left:0;top:0;z-index:2147483646;width:28px;height:28px;margin:-14px 0 0 -14px;border-radius:50%;border:2px solid #ff4d4f;pointer-events:none;opacity:0}',
    '#gs-focus{position:fixed;left:0;top:0;z-index:2147483645;border:2px dashed #ffb020;border-radius:5px;pointer-events:none;display:none}',
    '#gs-label{position:fixed;left:0;top:0;z-index:2147483647;pointer-events:none;padding:1px 6px;border-radius:4px;background:#111;color:#fff;font:11px/1.7 -apple-system,"PingFang SC",monospace;opacity:0;transition:opacity 120ms}',
    '#gs-label::after{content:attr(data-label)}'
  ].join('\n');
  document.documentElement.appendChild(style);

  const cursor = document.createElement('div'); cursor.id = 'gs-cursor';
  const ripple = document.createElement('div'); ripple.id = 'gs-ripple';
  const focus = document.createElement('div'); focus.id = 'gs-focus';
  const label = document.createElement('div'); label.id = 'gs-label';
  [cursor, ripple, focus, label].forEach((node) => {
    node.setAttribute('data-gs-overlay', '1');
    node.setAttribute('aria-hidden', 'true');
    document.documentElement.appendChild(node);
  });

  window.__gsOverlay = {
    move(x, y) {
      cursor.style.display = 'block';
      cursor.style.transform = 'translate(' + x + 'px,' + y + 'px)';
    },
    click(x, y) {
      this.move(x, y);
      if (ripple.animate) {
        ripple.animate(
          [{ transform: 'scale(.35)', opacity: 1 }, { transform: 'scale(2.8)', opacity: 0 }],
          { duration: 520, easing: 'ease-out' }
        );
      }
    },
    focus(rect, text) {
      focus.style.display = 'block';
      focus.style.left = rect.left + 'px';
      focus.style.top = rect.top + 'px';
      focus.style.width = rect.width + 'px';
      focus.style.height = rect.height + 'px';
      label.style.left = rect.left + 'px';
      label.style.top = Math.max(rect.top - 22, 4) + 'px';
      label.setAttribute('data-label', text);
      label.style.opacity = '1';
      setTimeout(() => {
        focus.style.display = 'none';
        label.style.opacity = '0';
      }, 1600);
    }
  };
  window.__gsOverlayReady = true;
  return true;
})()`

// ensureBrowserOverlay 保证 overlay 存在；页面导航后需要重新注入
func (r *Runtime) ensureBrowserOverlay(ctx context.Context, rt *chromeRuntime) {
	if _, err := rt.evaluate(ctx, browserOverlayScript); err != nil {
		// 光标只是给人看的，注入失败不影响点击本身
		r.log.WarnKV("注入操作光标失败", "error", err)
	}
}
