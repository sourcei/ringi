// Package app assembles modules into the HTTP API.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/go-chi/chi/v5"
	oapimw "github.com/oapi-codegen/nethttp-middleware"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/sourcei/ringi/backend/internal/about"
	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/attendance"
	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/files"
	"github.com/sourcei/ringi/backend/internal/leave"
	"github.com/sourcei/ringi/backend/internal/notify"
	"github.com/sourcei/ringi/backend/internal/org"
	"github.com/sourcei/ringi/backend/internal/planner"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/buildinfo"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/crypto"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/httpx"
	"github.com/sourcei/ringi/backend/internal/platform/idempotency"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/kv"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/platform/ratelimit"
	"github.com/sourcei/ringi/backend/internal/platform/storage"
	"github.com/sourcei/ringi/backend/internal/report"
	"github.com/sourcei/ringi/backend/internal/tenant"
	"github.com/sourcei/ringi/backend/internal/timesheet"
	"github.com/sourcei/ringi/backend/internal/workflow"
)

// APIPrefix is where the versioned API is mounted.
const APIPrefix = "/api/v1"

// Deps are the shared infrastructure handles.
type Deps struct {
	Config config.Config
	Log    *slog.Logger
	DB     *db.DB
	// KV holds rate limits and the Idempotency-Key cache: Redis when API
	// processes are dedicated and replicated, memory in the single binary.
	KV    kv.Store
	Clock clock.Clock
	// Jobs enqueues background jobs inside the caller's transaction.
	Jobs *jobs.Enqueuer
}

// Services exposes module services for commands such as seeding.
type Services struct {
	Auth       *auth.Service
	Tenants    *tenant.Service
	Appearance *tenant.Appearance
	Org        *org.Service
	Employees  *employee.Service
	Keyring    *crypto.Keyring
	Notify     *notify.Service
	Workflow   *workflow.Engine
	Files      *files.Service
	Leave      *leave.Service
	Attendance *attendance.Service
	Reports    *report.Service
	Timesheets *timesheet.Service
	Planner    *planner.Service
}

// Aliases give each embedded module handler a distinct field name.
type (
	authAPI      = auth.Handler
	orgAPI       = org.Handler
	employeeAPI  = employee.Handler
	approvalAPI  = workflow.HTTPHandler
	notifyAPI    = notify.Handler
	filesAPI     = files.Handler
	leaveAPI     = leave.Handler
	attendAPI    = attendance.Handler
	reportAPI    = report.Handler
	timesheetAPI = timesheet.Handler
	plannerAPI   = planner.Handler
	tenantAPI    = tenant.Handler
	aboutAPI     = about.Handler
)

// server composes every module's handler into api.StrictServerInterface.
type server struct {
	*authAPI
	*orgAPI
	*employeeAPI
	*approvalAPI
	*notifyAPI
	*filesAPI
	*leaveAPI
	*attendAPI
	*reportAPI
	*timesheetAPI
	*plannerAPI
	*tenantAPI
	*aboutAPI
}

// NewServices wires the module services.
func NewServices(d Deps) (Services, error) {
	cfg := d.Config
	tenants := tenant.NewService(d.DB, d.Clock)
	recorder := audit.NewRecorder(d.Clock)
	authSvc := auth.NewService(d.DB, d.Clock,
		auth.NewHasher(cfg.Argon2),
		auth.NewTokens(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		tenants, recorder,
		auth.Options{
			DefaultTenant: cfg.DefaultTenant,
			BaseDomain:    cfg.BaseDomain, AccessTTL: cfg.AccessTokenTTL, RefreshTTL: cfg.RefreshTokenTTL,
			PublicURL: cfg.PublicURL,
		})
	authSvc.SetJobs(d.Jobs)
	var previous [][]byte
	if len(cfg.MasterKeyPrevious) > 0 {
		previous = append(previous, cfg.MasterKeyPrevious)
	}
	keyring, err := crypto.NewKeyring(cfg.MasterKey, d.DB, previous...)
	if err != nil {
		return Services{}, err
	}
	authSvc.EnableSSO(auth.SSOOptions{Keys: keyring, AllowPrivateIssuers: cfg.SSOAllowPrivateIssuers})
	orgSvc := org.NewService(d.DB, d.Clock, recorder)
	employees := employee.NewService(d.DB, d.Clock, recorder, authSvc, orgSvc, keyring)
	notifier := notify.NewService(d.DB, d.Clock, d.Jobs)
	if cfg.Push.Enabled() {
		notifier.EnablePush(cfg.Push.PublicKey)
	}
	orgSvc.SetSelf(orgSelf{dir: employees.Directory()})
	engine := workflow.NewEngine(d.DB, d.Clock, people{dir: employees.Directory(), auth: authSvc}, notifier, recorder)
	employees.SetApprovals(engine)
	engine.Register(workflow.RequestType{
		Key: employee.RequestTypeProfileChange, DefaultName: "Profile changes",
		DefaultSteps: []workflow.Step{{Resolver: workflow.ResolverRole, Role: string(authz.RoleHRAdmin)}},
		Handler:      employees.ChangeApprovals(),
	})
	store, err := storage.New(context.Background(), cfg.Storage)
	if err != nil {
		return Services{}, err
	}
	fileSvc := files.NewService(d.DB, store, d.Clock, recorder, cfg.MaxUploadBytes)
	leaveSvc := leave.NewService(leave.Deps{DB: d.DB, Clock: d.Clock, People: leavePeople{dir: employees.Directory()}, Org: leaveOrg{org: orgSvc},
		Files: fileSvc, Tenants: tenantClock{tenants: tenants}, Notify: notifier, Audit: recorder})
	leaveSvc.SetApprovals(engine)
	engine.Register(workflow.RequestType{
		Key: leave.RequestType, DefaultName: "Leave",
		DefaultSteps: []workflow.Step{{Resolver: workflow.ResolverDirectManager}},
		Handler:      leaveSvc.Approvals(),
	})
	attendanceSvc := attendance.NewService(attendance.Deps{DB: d.DB, Clock: d.Clock, People: attendancePeople{dir: employees.Directory()},
		Org: attendanceOrg{org: orgSvc}, Leave: attendanceLeave{leave: leaveSvc}, Tenants: tenantClock{tenants: tenants}, Audit: recorder})
	attendanceSvc.SetApprovals(engine)
	engine.Register(workflow.RequestType{
		Key: attendance.RequestType, DefaultName: "Attendance corrections",
		DefaultSteps: []workflow.Step{{Resolver: workflow.ResolverDirectManager}},
		Handler:      attendanceSvc.Approvals(),
	})
	timesheetSvc := timesheet.NewService(timesheet.Deps{DB: d.DB, Clock: d.Clock,
		People:     timesheetPeople{dir: employees.Directory(), org: orgSvc, tenants: tenantClock{tenants: tenants}},
		Attendance: timesheetAttendance{att: attendanceSvc}, Audit: recorder})
	timesheetSvc.SetApprovals(engine)
	plannerSvc := planner.NewService(d.DB, d.Clock, plannerProjects{ts: timesheetSvc, dir: employees.Directory()}, recorder)
	timesheetSvc.SetPlanner(plannerSvc)
	engine.Register(workflow.RequestType{
		Key: timesheet.RequestType, DefaultName: "Timesheets",
		DefaultSteps: []workflow.Step{{Resolver: workflow.ResolverDirectManager}},
		Handler:      timesheetSvc.Approvals(),
	})
	reportSvc := report.NewService(d.DB, reportPeople{dir: employees.Directory(), org: orgSvc}, reportLeave{leave: leaveSvc}, reportAttendance{att: attendanceSvc})
	reportSvc.SetTimesheets(reportTimesheets{ts: timesheetSvc})
	return Services{Auth: authSvc, Tenants: tenants, Org: orgSvc, Employees: employees, Keyring: keyring, Notify: notifier, Workflow: engine,
		Files: fileSvc, Leave: leaveSvc, Attendance: attendanceSvc, Reports: reportSvc, Timesheets: timesheetSvc, Planner: plannerSvc,
		Appearance: tenant.NewAppearance(d.DB, d.Clock, recorder)}, nil
}

// NewHandler builds the full HTTP handler: health checks plus /api/v1.
func NewHandler(d Deps, svcs Services) (http.Handler, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, err
	}
	public := httpx.Operations(spec, APIPrefix, httpx.IsPublic)
	idemExempt := httpx.Operations(spec, APIPrefix, httpx.IsIdempotencyExempt)

	strict := api.NewStrictHandlerWithOptions(server{
		authAPI:      auth.NewHandler(svcs.Auth, auth.CookieOptions{Secure: cookieSecure(d.Config.PublicURL), MaxAge: d.Config.RefreshTokenTTL}),
		orgAPI:       org.NewHandler(svcs.Org),
		employeeAPI:  employee.NewHandler(svcs.Employees),
		approvalAPI:  workflow.NewHandler(svcs.Workflow),
		notifyAPI:    notify.NewHandler(svcs.Notify),
		filesAPI:     files.NewHandler(svcs.Files),
		leaveAPI:     leave.NewHandler(svcs.Leave),
		attendAPI:    attendance.NewHandler(svcs.Attendance),
		reportAPI:    report.NewHandler(svcs.Reports),
		timesheetAPI: timesheet.NewHandler(svcs.Timesheets),
		plannerAPI:   planner.NewHandler(svcs.Planner),
		tenantAPI:    tenant.NewHandler(svcs.Appearance),
		aboutAPI:     about.NewHandler(buildinfo.Version, d.Config.SourceURL),
	}, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			problem.Write(w, r, problem.ErrBadRequest.WithDetail("malformed request body").Wrap(err))
		},
		ResponseErrorHandlerFunc: problem.Write,
	})

	apiRouter := chi.NewRouter()
	apiRouter.Use(requestValidator(spec))
	apiRouter.NotFound(func(w http.ResponseWriter, r *http.Request) { problem.Write(w, r, problem.ErrNotFound) })
	apiRouter.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, r, problem.New(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed"))
	})
	apiHandler := api.HandlerWithOptions(strict, api.ChiServerOptions{
		BaseRouter: apiRouter,
		// Applied innermost-first: authentication runs before idempotency so
		// that idempotency keys are scoped to the caller.
		Middlewares: []api.MiddlewareFunc{
			idempotency.Middleware(d.KV, idemExempt.Contains),
			auth.Middleware(svcs.Auth, public),
			auth.WithHost,
		},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			problem.Write(w, r, problem.ErrBadRequest.WithDetail(err.Error()))
		},
	})

	limiter := ratelimit.New(d.KV, d.Log, d.Config.RateLimit)
	svcs.Auth.SetLimiter(limiter)
	clientIP := httpx.ClientIP(d.Config.TrustedProxies)
	authPath := func(p string) string { return APIPrefix + "/auth/" + p }
	root := chi.NewRouter()
	uploads := map[string]bool{APIPrefix + "/files": true, APIPrefix + "/employees/import": true}
	root.Use(httpx.RequestID, httpx.Recover, httpx.Observe(d.Log), httpx.SecurityHeaders,
		// JSON bodies are small; uploads get the file limit plus room for the
		// multipart envelope.
		httpx.LimitBody(1<<20, d.Config.MaxUploadBytes+(1<<20), func(r *http.Request) bool { return uploads[r.URL.Path] }),
		httpx.WithClientIP(clientIP),
		ratelimit.Middleware(limiter, clientIP,
			ratelimit.Rule{Name: "login", Method: http.MethodPost, Path: authPath("login"), Limit: max(d.Config.LoginsPerMinute, 1), Window: time.Minute},
			ratelimit.Rule{Name: "register", Method: http.MethodPost, Path: authPath("register"), Limit: max(d.Config.SignupsPerHour, 1), Window: time.Hour},
			ratelimit.Rule{Name: "refresh", Method: http.MethodPost, Path: authPath("refresh"), Limit: 300, Window: time.Minute},
			// Invite and reset links: guessing is hopeless (256-bit secrets),
			// but keep lookups and reset emails cheap to refuse.
			ratelimit.Rule{Name: "reset", Method: http.MethodPost, Path: authPath("password-reset"), Limit: 20, Window: time.Hour},
			ratelimit.Rule{Name: "links", Method: http.MethodPost, Path: authPath("links/lookup"), Limit: 60, Window: time.Minute},
			ratelimit.Rule{Name: "setpw", Method: http.MethodPost, Path: authPath("links/set-password"), Limit: 30, Window: time.Minute},
			// The sign-in page looks the organisation up on every visit, so it
			// shares the sign-in budget (offices share one address).
			ratelimit.Rule{Name: "signinorg", Method: http.MethodGet, Path: authPath("organisation"), Limit: max(d.Config.LoginsPerMinute, 1), Window: time.Minute},
			// Single sign-on: each step is one browser sign-in, so it shares
			// the sign-in budget.
			ratelimit.Rule{Name: "sso", Method: http.MethodGet, PathPrefix: authPath("sso/"), Limit: max(d.Config.LoginsPerMinute, 1), Window: time.Minute},
			ratelimit.Rule{Name: "ssoexchange", Method: http.MethodPost, Path: authPath("sso/exchange"), Limit: max(d.Config.LoginsPerMinute, 1), Window: time.Minute},
			ratelimit.Rule{Name: "orginvite", Method: http.MethodPost, Path: authPath("organisation-invites/lookup"), Limit: 30, Window: time.Minute},
			ratelimit.Rule{Name: "all", Limit: 6000, Window: time.Minute},
		))
	root.Get("/healthz", httpx.Liveness)
	root.Get("/readyz", httpx.Readiness(
		httpx.Check{Name: "postgres", Fn: d.DB.Pool.Ping},
		httpx.Check{Name: "kv", Fn: d.KV.Ping},
	))
	root.Mount(APIPrefix, apiHandler)
	root.NotFound(func(w http.ResponseWriter, r *http.Request) { problem.Write(w, r, problem.ErrNotFound) })

	return otelhttp.NewHandler(root, "ringi-api", otelhttp.WithFilter(func(r *http.Request) bool {
		return r.URL.Path != "/healthz" && r.URL.Path != "/readyz"
	})), nil
}

// requestValidator validates requests against the OpenAPI schema and renders
// failures as RFC 9457 problems. Rejected values are never echoed back.
func requestValidator(spec *openapi3.T) func(http.Handler) http.Handler {
	return oapimw.OapiRequestValidatorWithOptions(spec, &oapimw.Options{
		Options: openapi3filter.Options{
			AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			MultiError:         true,
		},
		SilenceServersWarning: true,
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, _ oapimw.ErrorHandlerOpts) {
			problem.Write(w, r, validationProblem(err))
		},
	})
}

// errTooLarge answers bodies over the size limit.
var errTooLarge = problem.New(http.StatusRequestEntityTooLarge, "payload_too_large", "Request body is too large")

func validationProblem(err error) *problem.Error {
	if mbe := (*http.MaxBytesError)(nil); errors.As(err, &mbe) {
		return errTooLarge
	}
	var fields []problem.FieldError
	collect(err, &fields)
	if len(fields) == 0 {
		var routeErr *routers.RouteError
		if errors.As(err, &routeErr) {
			return problem.ErrNotFound
		}
		return problem.ErrBadRequest.WithDetail("request does not match the API schema")
	}
	return problem.Validation(fields...)
}

func collect(err error, out *[]problem.FieldError) {
	var multi openapi3.MultiError
	if errors.As(err, &multi) {
		for _, e := range multi {
			collect(e, out)
		}
		return
	}
	var reqErr *openapi3filter.RequestError
	if errors.As(err, &reqErr) && reqErr.Err != nil {
		var inner openapi3.MultiError
		if errors.As(reqErr.Err, &inner) {
			collect(inner, out)
			return
		}
	}
	var schemaErr *openapi3.SchemaError
	if errors.As(err, &schemaErr) {
		field := strings.Join(schemaErr.JSONPointer(), ".")
		if reqErr != nil && reqErr.Parameter != nil {
			field = reqErr.Parameter.Name
		}
		*out = append(*out, problem.FieldError{Field: field, Code: "invalid", Message: schemaErr.Reason})
		return
	}
	if reqErr != nil && reqErr.Parameter != nil {
		*out = append(*out, problem.FieldError{Field: reqErr.Parameter.Name, Code: "invalid", Message: reqErr.Reason})
	}
}

// cookieSecure reports whether cookies should be HTTPS-only. Browsers accept
// Secure cookies on http://localhost too, so only plain HTTP on other hosts
// (a LAN demo, say) turns it off.
func cookieSecure(publicURL string) bool {
	u, err := url.Parse(publicURL)
	if err != nil {
		return true
	}
	h := u.Hostname()
	return u.Scheme == "https" || h == "localhost" || h == "127.0.0.1" || h == "::1"
}
