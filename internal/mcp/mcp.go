// docs/implementation-rules/internal-mcp.md#transports-and-registration
package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agentfeedback/agentfeedback/v4/internal/core"
	"github.com/agentfeedback/agentfeedback/v4/internal/skillgen"
	"github.com/agentfeedback/agentfeedback/v4/pkg/envelope"
)

type Config struct {
	Service       *core.Service
	Instructions  string
	ErrorBody     func(ctx context.Context, err error) []byte
	BuildFailed   func(w http.ResponseWriter, r *http.Request, err error)
	ObserveCreate func(created bool, err error)
	// docs/implementation-rules/internal-mcp.md#transports-and-registration
	CallContext func(ctx context.Context) context.Context
	Sessions    Sessions
	ContextFrom ContextFrom
}

type Handler struct {
	cfg  Config
	sdk  *sdk.StreamableHTTPHandler
	mu   sync.Mutex
	srvs map[connection]*sdk.Server
}

type connection struct{ base, preset string }

type connectionKey struct{}

// docs/operate.md#mcp-and-discovery
const RequestLimit = envelope.BodyLimit + 64<<10

// docs/implementation-rules/internal-mcp.md#transports-and-registration
const maxServers = 256

// docs/implementation-rules/internal-mcp.md#transports-and-registration
func New(cfg Config) *Handler {
	h := &Handler{cfg: cfg, srvs: map[connection]*sdk.Server{}}
	for _, c := range []connection{{"", ""}, {"", "p"}} {
		if _, err := NewServer(cfg, c.base, c.preset, ""); err != nil {
			panic("mcp: build server: " + err.Error())
		}
	}
	h.sdk = sdk.NewStreamableHTTPHandler(h.server, &sdk.StreamableHTTPOptions{
		Stateless: true,
		// docs/security.md#access-and-network
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        RequestLimit,
	})
	return h
}

func (h *Handler) For(base, preset string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := connection{base, preset}
		if _, err := h.lookup(c); err != nil {
			h.cfg.BuildFailed(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), connectionKey{}, c)
		h.sdk.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) server(r *http.Request) *sdk.Server {
	c, _ := r.Context().Value(connectionKey{}).(connection)
	s, _ := h.lookup(c)
	return s
}

func (h *Handler) lookup(c connection) (*sdk.Server, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.srvs[c]; ok {
		return s, nil
	}
	s, err := NewServer(h.cfg, c.base, c.preset, h.cfg.Service.Meta().ServiceVersion)
	if err != nil {
		return nil, err
	}
	if len(h.srvs) >= maxServers {
		clear(h.srvs)
	}
	h.srvs[c] = s
	return s, nil
}

func Instructions(base, extra string) (string, error) {
	b, err := skillgen.Render(skillgen.FormMCP, base)
	if err != nil {
		return "", err
	}
	text := string(b)
	if extra = strings.TrimSpace(extra); extra != "" {
		text = strings.TrimRight(text, "\n") + "\n\n" + extra
	}
	return text, nil
}

func NewServer(cfg Config, base, preset, version string) (*sdk.Server, error) {
	instructions, err := Instructions(base, cfg.Instructions)
	if err != nil {
		return nil, err
	}
	if cfg.Sessions != nil || cfg.ContextFrom != nil {
		instructions = strings.TrimRight(instructions, "\n") + "\n\n" + LocalGuidance
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "agentfeedback", Version: version},
		&sdk.ServerOptions{Instructions: instructions})
	deriveCallContext(s, cfg.CallContext)
	t := &tools{svc: cfg.Service, preset: preset, errorBody: cfg.ErrorBody, observeCreate: cfg.ObserveCreate,
		sessions: cfg.Sessions, contextFrom: cfg.ContextFrom}
	t.register(s)
	return s, nil
}

func deriveCallContext(s *sdk.Server, derive func(ctx context.Context) context.Context) {
	if derive == nil {
		return
	}
	s.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method == "tools/call" {
				ctx = derive(ctx)
			}
			return next(ctx, method, req)
		}
	})
}

// docs/implementation-rules/internal-mcp.md#transports-and-registration
func Preset(segment string) string {
	q, err := json.Marshal(segment)
	if err != nil {
		return ""
	}
	body := append(append([]byte(`{"project":`), q...), '}')
	env, _, err := envelope.DecodeWithLimits(body, len(body), envelope.MaxDepth)
	if err != nil {
		return ""
	}
	return env.Project
}
