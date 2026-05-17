// go-stress 复杂依赖链演示用 mock 商城服务
// 仅用于本地压测演示，无持久化，全部内存态
//
// 启动：go run ./testserver/mock/shop  （默认监听 127.0.0.1:3901）
// 依赖链：登录 -> 查商品 -> 下单 -> 支付 -> 查订单
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- 内存态 ----------

type order struct {
	OrderID   string  `json:"order_id"`
	UserID    string  `json:"user_id"`
	SKU       string  `json:"sku"`
	Qty       int     `json:"qty"`
	Amount    float64 `json:"amount"`
	Status    string  `json:"status"`
	PayNo     string  `json:"pay_no,omitempty"`
	CreatedAt string  `json:"created_at"`
}

var (
	orderMu sync.RWMutex
	orders  = map[string]*order{}

	totalReq  int64
	failReq   int64
	startedAt = time.Now()

	// 商品价格表：sku -> 单价
	catalog = map[string]float64{
		"SKU-A001": 99.00,
		"SKU-B002": 199.50,
		"SKU-C003": 19.90,
		"SKU-D004": 1299.00,
		"SKU-E005": 45.00,
	}
)

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strings.Repeat("0", n*2)
	}
	return hex.EncodeToString(b)
}

// ---------- 响应辅助 ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    0,
		"success": true,
		"message": "ok",
		"data":    data,
		"ts":      time.Now().UnixMilli(),
	})
}

func fail(w http.ResponseWriter, status, code int, msg string) {
	writeJSON(w, status, map[string]any{
		"code":    code,
		"success": false,
		"message": msg,
		"data":    nil,
		"ts":      time.Now().UnixMilli(),
	})
}

// 从 Authorization: Bearer <token> 里取用户 ID
// token 形如 "tk_<userID>_<随机>"，故意做成需要解析而非查表，压测时更真实
func authUser(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", false
	}
	const p = "Bearer "
	if !strings.HasPrefix(h, p) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, p))
	// token 形如 tk_<uid>_<rand>，uid 自身含下划线（u_xxxxxxxx），
	// 所以按最后一个下划线切，前缀再去掉 tk_
	idx := strings.LastIndex(token, "_")
	if idx <= 0 {
		return "", false
	}
	head := token[:idx]
	if !strings.HasPrefix(head, "tk_") {
		return "", false
	}
	uid := strings.TrimPrefix(head, "tk_")
	if uid == "" {
		return "", false
	}
	return uid, true
}

// ---------- 业务处理器 ----------

// POST /api/login  {"username":"...","password":"..."}
func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, http.StatusMethodNotAllowed, 405, "method not allowed")
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid json")
		return
	}
	if in.Username == "" || in.Password == "" {
		fail(w, http.StatusBadRequest, 400, "username and password required")
		return
	}
	// 演示用：密码前缀 "bad" 视为鉴权失败，便于验证错误分支
	if strings.HasPrefix(in.Password, "bad") {
		fail(w, http.StatusUnauthorized, 401, "invalid credentials")
		return
	}
	uid := "u_" + randHex(4)
	ok(w, map[string]any{
		"token":      fmt.Sprintf("tk_%s_%s", uid, randHex(8)),
		"user_id":    uid,
		"nickname":   in.Username,
		"expires_in": 7200,
	})
}

// GET /api/products?sku=SKU-A001   需要 token
func handleProduct(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, http.StatusMethodNotAllowed, 405, "method not allowed")
		return
	}
	if _, authed := authUser(r); !authed {
		fail(w, http.StatusUnauthorized, 401, "missing or invalid token")
		return
	}
	sku := r.URL.Query().Get("sku")
	if sku == "" {
		fail(w, http.StatusBadRequest, 400, "sku required")
		return
	}
	price, found := catalog[sku]
	if !found {
		fail(w, http.StatusNotFound, 404, "sku not found")
		return
	}
	ok(w, map[string]any{
		"sku":   sku,
		"name":  "商品-" + sku,
		"price": price,
		"stock": 10000,
		"tags":  []string{"stress", "demo"},
	})
}

// POST /api/orders  {"sku":"...","qty":2}   需要 token
func handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, http.StatusMethodNotAllowed, 405, "method not allowed")
		return
	}
	uid, authed := authUser(r)
	if !authed {
		fail(w, http.StatusUnauthorized, 401, "missing or invalid token")
		return
	}
	var in struct {
		SKU string `json:"sku"`
		Qty int    `json:"qty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, 400, "invalid json")
		return
	}
	if in.Qty <= 0 {
		in.Qty = 1
	}
	price, found := catalog[in.SKU]
	if !found {
		fail(w, http.StatusNotFound, 404, "sku not found")
		return
	}
	o := &order{
		OrderID:   randHex(16), // 32 位小写十六进制
		UserID:    uid,
		SKU:       in.SKU,
		Qty:       in.Qty,
		Amount:    math.Round(price*float64(in.Qty)*100) / 100,
		Status:    "created",
		CreatedAt: time.Now().Format(time.RFC3339),
	}
	orderMu.Lock()
	orders[o.OrderID] = o
	orderMu.Unlock()

	w.Header().Set("X-Order-Region", "cn-east-1") // 供 header 提取器演示
	ok(w, o)
}

// POST /api/orders/{order_id}/pay  {"pay_method":"alipay"}   需要 token
func handlePay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, http.StatusMethodNotAllowed, 405, "method not allowed")
		return
	}
	uid, authed := authUser(r)
	if !authed {
		fail(w, http.StatusUnauthorized, 401, "missing or invalid token")
		return
	}
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/orders/"), "/pay")
	if id == "" || strings.Contains(id, "/") {
		fail(w, http.StatusBadRequest, 400, "bad order id")
		return
	}

	orderMu.Lock()
	o, found := orders[id]
	if found {
		if o.UserID != uid {
			orderMu.Unlock()
			fail(w, http.StatusForbidden, 403, "order not owned by user")
			return
		}
		o.Status = "paid"
		o.PayNo = "PAY" + randHex(8)
	}
	orderMu.Unlock()

	if !found {
		fail(w, http.StatusNotFound, 404, "order not found")
		return
	}

	w.Header().Set("X-Pay-Channel", "alipay") // 供 header 提取器演示
	ok(w, map[string]any{
		"order_id": o.OrderID,
		"pay_no":   o.PayNo,
		"status":   o.Status,
		"amount":   o.Amount,
		"paid_at":  time.Now().Format(time.RFC3339),
	})
}

// GET /api/orders/{order_id}   需要 token
func handleGetOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, http.StatusMethodNotAllowed, 405, "method not allowed")
		return
	}
	uid, authed := authUser(r)
	if !authed {
		fail(w, http.StatusUnauthorized, 401, "missing or invalid token")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/orders/")
	orderMu.RLock()
	o, found := orders[id]
	orderMu.RUnlock()
	if !found {
		fail(w, http.StatusNotFound, 404, "order not found")
		return
	}
	if o.UserID != uid {
		fail(w, http.StatusForbidden, 403, "order not owned by user")
		return
	}
	ok(w, o)
}

// GET /api/health
func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"uptime_s":  int64(time.Since(startedAt).Seconds()),
		"orders":    len(orders),
		"total_req": atomic.LoadInt64(&totalReq),
	})
}

// GET /api/flaky?rate=0.1  按概率返回 500，用于演示错误归因
func handleFlaky(w http.ResponseWriter, r *http.Request) {
	rate := 0.1
	if v := r.URL.Query().Get("rate"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			rate = f
		}
	}
	b := make([]byte, 1)
	_, _ = rand.Read(b)
	if float64(b[0])/255.0 < rate {
		atomic.AddInt64(&failReq, 1)
		fail(w, http.StatusInternalServerError, 500, "injected failure")
		return
	}
	ok(w, map[string]any{"flaky": true, "rate": rate})
}

// 统一计数中间件
func counter(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&totalReq, 1)
		next(w, r)
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:3901", "listen address")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", counter(handleLogin))
	mux.HandleFunc("/api/products", counter(handleProduct))
	mux.HandleFunc("/api/orders", counter(handleCreateOrder))
	mux.HandleFunc("/api/orders/", counter(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/pay") {
			handlePay(w, r)
			return
		}
		handleGetOrder(w, r)
	}))
	mux.HandleFunc("/api/health", counter(handleHealth))
	mux.HandleFunc("/api/flaky", counter(handleFlaky))

	srv := &http.Server{
		Addr:         *addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}
	log.Printf("mock shop listening on http://%s", *addr)
	log.Printf("routes: POST /api/login | GET /api/products | POST /api/orders | POST /api/orders/{id}/pay | GET /api/orders/{id} | GET /api/health | GET /api/flaky")
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
