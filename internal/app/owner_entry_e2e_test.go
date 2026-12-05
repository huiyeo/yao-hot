package app_test

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huiyeo/yao-hot/internal/app"
	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/testkit"
)

// loginForm 构造站主密码表单。
func loginForm(password string) url.Values {
	return url.Values{"password": {password}}
}

// postLogin 向站主入口提交一次密码，返回响应；clientIP 为空时使用默认来源地址。
func postLogin(t *testing.T, srvURL, ownerPath, clientIP string, form url.Values) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srvURL+"/"+ownerPath, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new login request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if clientIP != "" {
		req.Header.Set("X-Forwarded-For", clientIP)
	}
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST login: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read login body: %v", err)
	}
	return resp, string(raw)
}

// TestGuestAdminAddressesLookExactlyLikeMissingPaths 验证访客访问站主后台任意地址
// 与访问一个不存在的地址得到完全一致的响应。
func TestGuestAdminAddressesLookExactlyLikeMissingPaths(t *testing.T) {
	h := testkit.NewHarness(t)
	guest := h.NewClient()

	baseResp, baseBody := h.GetHTML(guest, "/definitely-missing-path")
	if baseResp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing path expected 404, got %d", baseResp.StatusCode)
	}

	for _, path := range []string{"/admin", "/admin/login", "/admin/diagnostics", "/admin/jobs", "/admin/api/interests", "/admin/api/jobs/runs", "/admin/anything/else"} {
		resp, body := h.GetHTML(guest, path)
		if resp.StatusCode != baseResp.StatusCode || body != baseBody {
			t.Fatalf("guest GET %s must look like a missing path: got %d body=%q want %d body=%q", path, resp.StatusCode, body, baseResp.StatusCode, baseBody)
		}
	}

	logoutResp, logoutBody := postLogin(t, h.Server.URL, "admin/logout", "", url.Values{})
	if logoutResp.StatusCode != http.StatusNotFound || logoutBody != baseBody {
		t.Fatalf("guest POST /admin/logout must look like a missing path, got %d body=%q", logoutResp.StatusCode, logoutBody)
	}
}

// TestOwnerEntryPageServesLoginForm 验证站主入口渲染登录页且要求搜索引擎不收录。
func TestOwnerEntryPageServesLoginForm(t *testing.T) {
	h := testkit.NewHarness(t)
	guest := h.NewClient()

	resp, body := h.GetHTML(guest, "/"+h.OwnerPath)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET owner entry expected 200, got %d", resp.StatusCode)
	}
	for _, want := range []string{`type="password"`, `action="/` + h.OwnerPath + `"`, `<meta name="robots" content="noindex" />`} {
		if !strings.Contains(body, want) {
			t.Fatalf("owner entry page missing %q", want)
		}
	}
	for _, path := range []string{"/robots.txt", "/sitemap.xml"} {
		_, text := h.GetHTML(guest, path)
		if strings.Contains(text, h.OwnerPath) {
			t.Fatalf("%s must not disclose the owner entry path", path)
		}
	}
}

// TestOwnerLoginThrottlePerIP 验证同一 IP 失败满 5 次后被拒绝，窗口过后恢复。
func TestOwnerLoginThrottlePerIP(t *testing.T) {
	h := testkit.NewHarness(t)
	h.Clock.Set(time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation))

	for i := 0; i < 5; i++ {
		resp, _ := postLogin(t, h.Server.URL, h.OwnerPath, "198.51.100.7", loginForm("wrong-password"))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d expected 401, got %d", i+1, resp.StatusCode)
		}
	}
	blocked, body := postLogin(t, h.Server.URL, h.OwnerPath, "198.51.100.7", loginForm(h.AdminPassword))
	if blocked.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("6th attempt expected 429, got %d body=%s", blocked.StatusCode, body)
	}
	retryAfter, err := strconv.Atoi(blocked.Header.Get("Retry-After"))
	if err != nil || retryAfter <= 0 || retryAfter > 15*60 {
		t.Fatalf("expected Retry-After within 15 minutes, got %q", blocked.Header.Get("Retry-After"))
	}
	if !strings.Contains(body, "尝试过于频繁") {
		t.Fatalf("throttled login page must explain the refusal, got %s", body)
	}

	// 另一个 IP 不受影响。
	other, _ := postLogin(t, h.Server.URL, h.OwnerPath, "203.0.113.9", loginForm(h.AdminPassword))
	if other.StatusCode != http.StatusSeeOther {
		t.Fatalf("other IP expected 303, got %d", other.StatusCode)
	}

	h.Clock.Set(h.Clock.Now().Add(16 * time.Minute))
	recovered, _ := postLogin(t, h.Server.URL, h.OwnerPath, "198.51.100.7", loginForm(h.AdminPassword))
	if recovered.StatusCode != http.StatusSeeOther {
		t.Fatalf("after the window expected 303, got %d", recovered.StatusCode)
	}
}

// TestOwnerLoginSuccessResetsThrottle 验证登录成功会清空该 IP 的失败计数。
func TestOwnerLoginSuccessResetsThrottle(t *testing.T) {
	h := testkit.NewHarness(t)
	h.Clock.Set(time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation))

	for i := 0; i < 4; i++ {
		resp, _ := postLogin(t, h.Server.URL, h.OwnerPath, "192.0.2.44", loginForm("wrong-password"))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d expected 401, got %d", i+1, resp.StatusCode)
		}
	}
	good, _ := postLogin(t, h.Server.URL, h.OwnerPath, "192.0.2.44", loginForm(h.AdminPassword))
	if good.StatusCode != http.StatusSeeOther || good.Header.Get("Location") != "/admin" {
		t.Fatalf("expected 303 -> /admin, got %d loc=%q", good.StatusCode, good.Header.Get("Location"))
	}
	if len(good.Cookies()) == 0 {
		t.Fatalf("successful login must issue the session cookie")
	}

	for i := 0; i < 4; i++ {
		resp, _ := postLogin(t, h.Server.URL, h.OwnerPath, "192.0.2.44", loginForm("wrong-password"))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("post-success failure %d expected 401, got %d", i+1, resp.StatusCode)
		}
	}
}

// TestOwnerLoginThrottleGlobal 验证全站失败满 50 次后连从未失败的新 IP 也被拒绝。
func TestOwnerLoginThrottleGlobal(t *testing.T) {
	h := testkit.NewHarness(t)
	h.Clock.Set(time.Date(2026, 12, 2, 10, 0, 0, 0, clock.ShanghaiLocation))

	for i := 0; i < 50; i++ {
		ip := fmt.Sprintf("198.18.%d.%d", i/200, i%200+1)
		resp, _ := postLogin(t, h.Server.URL, h.OwnerPath, ip, loginForm("wrong-password"))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("global failure %d expected 401, got %d", i+1, resp.StatusCode)
		}
	}
	fresh, _ := postLogin(t, h.Server.URL, h.OwnerPath, "203.0.113.200", loginForm(h.AdminPassword))
	if fresh.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after global limit expected 429 for a fresh IP, got %d", fresh.StatusCode)
	}
}

// TestOwnerLogoutReturnsHome 验证退出登录回到首页，之后后台地址恢复成不存在的地址。
func TestOwnerLogoutReturnsHome(t *testing.T) {
	h := testkit.NewHarness(t)
	owner := h.LoginAsOwner()

	adminResp, _ := h.GetHTML(owner, "/admin")
	if adminResp.StatusCode != http.StatusOK {
		t.Fatalf("owner GET /admin expected 200, got %d", adminResp.StatusCode)
	}

	form := url.Values{}
	req, err := http.NewRequest(http.MethodPost, h.Server.URL+"/admin/logout", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new logout request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	logoutResp, err := owner.Do(req)
	if err != nil {
		t.Fatalf("POST /admin/logout: %v", err)
	}
	logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusSeeOther || logoutResp.Header.Get("Location") != "/" {
		t.Fatalf("expected 303 -> /, got %d loc=%q", logoutResp.StatusCode, logoutResp.Header.Get("Location"))
	}

	afterResp, _ := h.GetHTML(owner, "/admin")
	if afterResp.StatusCode != http.StatusNotFound {
		t.Fatalf("after logout GET /admin expected 404, got %d", afterResp.StatusCode)
	}
}

// TestOwnerEntryRejectsWrongPaths 验证站主入口路径的合法性校验在启动阶段生效。
func TestOwnerEntryRejectsWrongPaths(t *testing.T) {
	cases := map[string]string{
		"empty":       "",
		"too short":   "short-path",
		"uppercase":   "OwnerEntry0123456789",
		"punctuation": "owner_entry_0123456789",
		"slash":       "owner/entry/0123456789",
	}
	for name, ownerPath := range cases {
		_, err := app.New(app.Config{
			DBPath:        filepath.Join(t.TempDir(), "owner-path.db"),
			AdminPassword: "owner-password",
			OwnerPath:     ownerPath,
			SessionSecret: "{{SECRET_6rzhbuvo}}",
		})
		if err == nil {
			t.Fatalf("expected app.New to reject owner path %q (%s)", ownerPath, name)
		}
	}
}
