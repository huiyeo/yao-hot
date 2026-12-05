package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/huiyeo/yao-hot/internal/auth"
	"github.com/huiyeo/yao-hot/internal/clock"
	"github.com/huiyeo/yao-hot/internal/domain"
	"github.com/huiyeo/yao-hot/internal/ingest"
	"github.com/huiyeo/yao-hot/internal/store"
)

const maxJSONBodyBytes int64 = 1 << 20 // 1 MiB cap for admin JSON payloads (ADR-0003)

// minOwnerPathLength 是站主入口路径的最短长度。
const minOwnerPathLength = 16

// ownerPathPattern 限定站主入口路径只含小写字母、数字与连字符。
var ownerPathPattern = regexp.MustCompile(`^[a-z0-9-]{16,}$`)

// ValidateOwnerPath 校验站主入口路径（环境变量 YAO_HOT_OWNER_PATH）：
// 非空、只含小写字母数字与连字符、长度不少于 minOwnerPathLength。
func ValidateOwnerPath(path string) error {
	if !ownerPathPattern.MatchString(path) {
		return fmt.Errorf("YAO_HOT_OWNER_PATH must be at least %d characters and contain only lowercase letters, digits, and hyphens", minOwnerPathLength)
	}
	return nil
}

// PipelineRunner exposes the selection queue, embedding recomputation, and heat refresh boundaries.
type PipelineRunner interface {
	Trigger()
	ProcessPending(ctx context.Context) (domain.PipelineRunSummary, error)
	RecomputeRecentEmbeddings(ctx context.Context) (domain.EmbeddingRecomputeSummary, error)
	RefreshHeatSnapshots(ctx context.Context) (domain.HeatRefreshSummary, error)
}

// MaterialTranslator performs on-demand full-text Chinese translation via the configured translate model.
type MaterialTranslator interface {
	TranslateFullText(ctx context.Context, mat domain.Material) (translatedBody string, model string, err error)
}

// MaintenanceRunner executes lifecycle and disaster-recovery jobs (72h expiry, 30d body cleanup, R2 backup).
type MaintenanceRunner interface {
	R2Configured() bool
	R2MissingFields() []string
	R2RetentionDays() int
	RunExpiry(ctx context.Context, mode domain.JobTriggerMode) (domain.ExpiryRunResult, error)
	RunBodyCleanup(ctx context.Context, mode domain.JobTriggerMode) (domain.BodyCleanupRunResult, error)
	RunR2Backup(ctx context.Context, mode domain.JobTriggerMode) (domain.BackupRunResult, error)
}

type translateFlight struct {
	done chan struct{}
	res  domain.MaterialTranslation
	err  error
}

// Server wires HTTP routes for public reading pages and owner admin management.
type Server struct {
	store            *store.Store
	auth             *auth.Manager
	collector        *ingest.Collector
	pipeline         PipelineRunner
	translator       MaterialTranslator
	maintenance      MaintenanceRunner
	clk              clock.Clock
	tmpl             *templates
	mux              *http.ServeMux
	publicBaseURL    string
	cache            *guestCache
	limiter          *tieredRateLimiter
	ownerPath        string
	loginThrottle    *loginThrottle
	translateMu      sync.Mutex
	translateFlights map[int64]*translateFlight
}

// ServerOptions configures public-facing HTTP behavior (base URL, owner entry path, and rate-limit thresholds).
type ServerOptions struct {
	PublicBaseURL string
	OwnerPath     string
	RateLimits    RateLimitConfig
}

// NewServer constructs a configured HTTP handler for yao-hot.
func NewServer(st *store.Store, am *auth.Manager, collector *ingest.Collector, pipeline PipelineRunner, translator MaterialTranslator, maintenance MaintenanceRunner, clk clock.Clock, opts ...ServerOptions) (*Server, error) {
	tmpl, err := loadTemplates()
	if err != nil {
		return nil, err
	}
	var opt ServerOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	if err := ValidateOwnerPath(opt.OwnerPath); err != nil {
		return nil, err
	}
	s := &Server{
		store:            st,
		auth:             am,
		collector:        collector,
		pipeline:         pipeline,
		translator:       translator,
		maintenance:      maintenance,
		clk:              clk,
		tmpl:             tmpl,
		mux:              http.NewServeMux(),
		publicBaseURL:    strings.TrimRight(strings.TrimSpace(opt.PublicBaseURL), "/"),
		cache:            newGuestCache(defaultGuestCacheTTL, defaultGuestCacheMaxEntries, defaultGuestCacheMaxTotalBytes, defaultGuestCacheMaxEntryBytes),
		limiter:          newTieredRateLimiter(opt.RateLimits),
		loginThrottle:    newLoginThrottle(),
		ownerPath:        "/" + opt.OwnerPath,
		translateFlights: make(map[int64]*translateFlight),
	}
	s.registerRoutes()
	return s, nil
}

// ServeHTTP delegates to the configured ServeMux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 站主入口路径只接受 GET 与 POST，其他方法直接当作不存在的地址。
	if r.URL.Path == s.ownerPath && r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	// /admin/ 开头的任何请求都要求已登录的站主；405 同样会暴露站主页面地址的存在，
	// 因此未登录一律 404，已登录访问不存在的地址也得到 404。
	if strings.HasPrefix(r.URL.Path, "/admin/") && !s.auth.IsOwnerRequest(r) {
		http.NotFound(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /{$}", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleHomePage)))
	s.mux.HandleFunc("GET /interests/{slug}", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleInterestPage)))
	s.mux.HandleFunc("GET /interests/{slug}/rss.xml", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handlePublicInterestRSS)))
	s.mux.HandleFunc("GET /events/{id}", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleEventDetailPage)))
	s.mux.HandleFunc("GET /digest", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleLatestDigestPage)))
	s.mux.HandleFunc("GET /digest/rss.xml", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handlePublicDigestRSS)))
	s.mux.HandleFunc("GET /digest/{date}", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleDigestByDatePage)))
	s.mux.HandleFunc("GET /digests", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleDigestArchivePage)))
	s.mux.HandleFunc("GET /rss/private/interests/{slug}/{token}", s.handlePrivateInterestRSS)
	s.mux.HandleFunc("GET /rss/private/digest/{token}", s.handlePrivateDigestRSS)
	s.mux.HandleFunc("GET /api/events/hot", s.withRateLimit(rateTierPublic, s.handleHotEventsAPI))
	s.mux.HandleFunc("GET /api/events/{id}", s.withRateLimit(rateTierPublic, s.handleEventDetailAPI))
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /static/og-card.svg", s.handleOGCardSVG)
	s.mux.HandleFunc("GET /robots.txt", s.withRateLimit(rateTierPublic, s.handleRobotsTxt))
	s.mux.HandleFunc("GET /sitemap.xml", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleSitemapXML)))
	s.mux.HandleFunc("GET /materials", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleMaterialsPage)))
	s.mux.HandleFunc("GET /materials/{id}", s.withRateLimit(rateTierPublic, s.withGuestCache(s.handleMaterialDetailPage)))
	s.mux.HandleFunc("POST /api/materials/{id}/translate", s.withRateLimit(rateTierTranslate, s.handleTranslateMaterialAPI))
	s.mux.HandleFunc("GET /search", s.withRateLimit(rateTierSearch, s.handleSearchPage))

	// 站主入口：只有站主知道的秘密网址，公开界面上不得出现任何指向它的链接。
	s.mux.HandleFunc("GET "+s.ownerPath, s.withRateLimit(rateTierPublic, s.handleLoginPage))
	s.mux.HandleFunc("POST "+s.ownerPath, s.handleLoginSubmit)

	s.ownerRoute("POST", "/admin/logout", s.requireOwnerPage(s.handleLogout))
	s.ownerRoute("GET", "/admin", s.requireOwnerPage(s.handleAdminPage))
	s.ownerRoute("GET", "/admin/diagnostics", s.requireOwnerPage(s.handleDiagnosticsPage))
	s.ownerRoute("GET", "/admin/jobs", s.requireOwnerPage(s.handleAdminJobsPage))
	s.ownerRoute("POST", "/admin/interests", s.requireOwnerPage(s.handleCreateInterestForm))

	s.ownerRoute("GET", "/admin/api/interests", s.requireOwnerAPI(s.handleListInterests))
	s.ownerRoute("POST", "/admin/api/interests", s.requireOwnerAPI(s.handleCreateInterestAPI))
	s.ownerRoute("PUT", "/admin/api/interests/{id}", s.requireOwnerAPI(s.handleUpdateInterestAPI))
	s.ownerRoute("DELETE", "/admin/api/interests/{id}", s.requireOwnerAPI(s.handleDeleteInterestAPI))

	s.ownerRoute("GET", "/admin/api/sources", s.requireOwnerAPI(s.handleListSourcesAPI))
	s.ownerRoute("POST", "/admin/api/sources", s.requireOwnerAPI(s.handleCreateSourceAPI))
	s.ownerRoute("PUT", "/admin/api/sources/{id}", s.requireOwnerAPI(s.handleUpdateSourceAPI))
	s.ownerRoute("POST", "/admin/api/sources/preview", s.requireOwnerAPI(s.handlePreviewSourceAPI))
	s.ownerRoute("POST", "/admin/api/sources/{id}/collect", s.requireOwnerAPI(s.handleCollectSourceAPI))
	s.ownerRoute("POST", "/admin/sources/{id}/collect", s.requireOwnerPage(s.handleCollectSourceForm))

	s.ownerRoute("GET", "/admin/api/models", s.requireOwnerAPI(s.handleListModelsAPI))
	s.ownerRoute("PUT", "/admin/api/models/{step}", s.requireOwnerAPI(s.handleUpdateModelAPI))
	s.ownerRoute("GET", "/admin/api/budget", s.requireOwnerAPI(s.handleGetBudgetAPI))
	s.ownerRoute("PUT", "/admin/api/budget", s.requireOwnerAPI(s.handleUpdateBudgetAPI))
	s.ownerRoute("POST", "/admin/api/pipeline/run", s.requireOwnerAPI(s.handleRunPipelineAPI))
	s.ownerRoute("POST", "/admin/api/embeddings/recompute", s.requireOwnerAPI(s.handleRecomputeEmbeddingsAPI))
	s.ownerRoute("POST", "/admin/api/events/heat/refresh", s.requireOwnerAPI(s.handleRefreshHeatAPI))
	s.ownerRoute("POST", "/admin/api/digests/generate", s.requireOwnerAPI(s.handleGenerateDigestAPI))
	s.ownerRoute("GET", "/admin/api/diagnostics", s.requireOwnerAPI(s.handleListDiagnosticsAPI))
	s.ownerRoute("GET", "/admin/api/diagnostics/{id}", s.requireOwnerAPI(s.handleGetDiagnosticAPI))
	s.ownerRoute("GET", "/admin/api/events", s.requireOwnerAPI(s.handleListAdminEventsAPI))
	s.ownerRoute("POST", "/admin/api/corrections/selections", s.requireOwnerAPI(s.handleCorrectSelectionAPI))
	s.ownerRoute("POST", "/admin/api/corrections/selections/unlock", s.requireOwnerAPI(s.handleUnlockSelectionAPI))
	s.ownerRoute("POST", "/admin/api/corrections/events/move", s.requireOwnerAPI(s.handleMoveMaterialEventAPI))
	s.ownerRoute("POST", "/admin/api/corrections/events/merge", s.requireOwnerAPI(s.handleMergeEventsAPI))
	s.ownerRoute("POST", "/admin/api/corrections/events/split", s.requireOwnerAPI(s.handleSplitMaterialEventAPI))
	s.ownerRoute("POST", "/admin/api/corrections/events/unlock", s.requireOwnerAPI(s.handleUnlockEventGroupingAPI))
	s.ownerRoute("GET", "/admin/api/rss/tokens", s.requireOwnerAPI(s.handleListRSSTokensAPI))
	s.ownerRoute("POST", "/admin/api/rss/interests/{id}/rotate", s.requireOwnerAPI(s.handleRotateInterestRSSTokenAPI))
	s.ownerRoute("POST", "/admin/api/rss/digest-token/rotate", s.requireOwnerAPI(s.handleRotateDigestRSSTokenAPI))

	s.ownerRoute("GET", "/admin/api/jobs/runs", s.requireOwnerAPI(s.handleListJobRunsAPI))
	s.ownerRoute("POST", "/admin/api/jobs/expiry/run", s.requireOwnerAPI(s.handleRunExpiryJobAPI))
	s.ownerRoute("POST", "/admin/api/jobs/body-cleanup/run", s.requireOwnerAPI(s.handleRunBodyCleanupJobAPI))
	s.ownerRoute("POST", "/admin/api/jobs/r2-backup/run", s.requireOwnerAPI(s.handleRunR2BackupJobAPI))

	s.mux.HandleFunc("/admin/", http.NotFound)

	s.mux.HandleFunc("POST /api/push", s.handleExternalPushAPI)
}

// ownerRoute 注册一条站主路由；未定义的其他方法与未登录的请求由 ServeHTTP 统一返回 404。
func (s *Server) ownerRoute(method, path string, next http.HandlerFunc) {
	s.mux.HandleFunc(method+" "+path, next)
}

func (s *Server) requestBaseURL(r *http.Request) string {
	if s.publicBaseURL != "" {
		return s.publicBaseURL
	}
	scheme := "http"
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		if idx := strings.IndexByte(proto, ','); idx >= 0 {
			proto = strings.TrimSpace(proto[:idx])
		}
		if proto == "http" || proto == "https" {
			scheme = proto
		}
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func (s *Server) requireOwnerPage(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.auth.IsOwnerRequest(r) {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (s *Server) requireOwnerAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.auth.IsOwnerRequest(r) {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) handleMaterialsPage(w http.ResponseWriter, r *http.Request) {
	isOwner := s.auth.IsOwnerRequest(r)
	interests, err := s.store.ListInterests(r.Context(), !isOwner)
	if err != nil {
		http.Error(w, "load interests failed", http.StatusInternalServerError)
		return
	}
	materials, err := s.store.ListMaterials(r.Context(), isOwner, 200)
	if err != nil {
		http.Error(w, "load materials failed", http.StatusInternalServerError)
		return
	}
	s.renderPage(w, r, http.StatusOK, "materials.html", map[string]any{
		"PageTitle":       "全部资料",
		"MetaDescription": "浏览 yao-hot 公开关注领域最新采集的原始资料列表。",
		"ActiveNav":       "materials",
		"IsOwner":         isOwner,
		"Interests":       interests,
		"Materials":       materials,
	})
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if s.auth.IsOwnerRequest(r) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	s.renderLogin(w, http.StatusOK, "")
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	ip := extractClientIP(r)
	if allowed, retryAfter := s.loginThrottle.Allow(ip, s.clk.Now()); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.renderLogin(w, http.StatusTooManyRequests, "尝试过于频繁，请稍后再试")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, http.StatusBadRequest, "表单解析失败")
		return
	}
	if !s.auth.VerifyPassword(r.FormValue("password")) {
		s.loginThrottle.RecordFailure(ip, s.clk.Now())
		s.renderLogin(w, http.StatusUnauthorized, "站主密码错误")
		return
	}
	s.loginThrottle.Reset(ip)
	http.SetCookie(w, s.auth.IssueCookie())
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// renderLogin 渲染站主入口页面；errMsg 为空时不显示错误提示。
func (s *Server) renderLogin(w http.ResponseWriter, status int, errMsg string) {
	data := map[string]any{
		"PageTitle":   "站主登录",
		"IsOwner":     false,
		"NoIndex":     true,
		"LoginAction": s.ownerPath,
	}
	if errMsg != "" {
		data["Error"] = errMsg
	}
	s.tmpl.render(w, status, "login.html", data)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, s.auth.ClearCookie())
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	interests, err := s.store.ListInterests(r.Context(), false)
	if err != nil {
		http.Error(w, "load interests failed", http.StatusInternalServerError)
		return
	}
	sources, err := s.store.ListSources(r.Context())
	if err != nil {
		http.Error(w, "load sources failed", http.StatusInternalServerError)
		return
	}
	modelCfgs, err := s.store.ListModelConfigs(r.Context())
	if err != nil {
		http.Error(w, "load model configs failed", http.StatusInternalServerError)
		return
	}
	modelViews := make([]domain.ModelStepConfigView, 0, len(modelCfgs))
	for _, cfg := range modelCfgs {
		modelViews = append(modelViews, cfg.View())
	}
	budget, err := s.store.GetBudgetStatus(r.Context(), s.clk.Now())
	if err != nil {
		http.Error(w, "load budget status failed", http.StatusInternalServerError)
		return
	}
	interestNames := make(map[int64]string, len(interests))
	for _, it := range interests {
		interestNames[it.ID] = it.Name
	}
	digestTok, rssViews, _ := s.buildRSSTokenViews(r.Context())
	s.tmpl.render(w, http.StatusOK, "admin.html", map[string]any{
		"PageTitle":      "站主后台",
		"ActiveNav":      "admin",
		"IsOwner":        true,
		"Interests":      interests,
		"InterestNames":  interestNames,
		"Sources":        sources,
		"Models":         modelViews,
		"Budget":         budget,
		"OwnerDigestRSS": privateDigestRSSPath(digestTok),
		"InterestRSS":    rssViews,
	})
}

func parsePathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	return json.NewDecoder(r.Body).Decode(dst)
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidOperation):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, store.ErrInterestColorsExhausted):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "八种标识色都已被现有关注领域占用，请先选择一个已有的颜色"})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case errors.Is(err, store.ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "conflict"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
