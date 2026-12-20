// Package server is the MCP server: it reads mail and creates drafts for the
// accounts the user granted, and nothing else.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"

	"github.com/edwrdq/thundergopher/cmd/thundergopher-mcp/internal/audit"
	"github.com/edwrdq/thundergopher/config"
)

const (
	defaultResults = 20
	maxResults     = 50
	maxQueryRunes  = 256
	maxBodyRunes   = 20000
	ratePerMinute  = 30
	rateBurst      = 10
	callTimeout    = 30 * time.Second
)

// Auditor records calls. Check reports whether Write is expected to work.
type Auditor interface {
	Check() error
	Write(audit.Entry) error
}

// Options configure the server. Zero limits mean the defaults.
type Options struct {
	// ReadOnly forbids drafts. It can only tighten the configuration.
	ReadOnly bool
	Audit    Auditor // required

	DefaultResults int
	MaxResults     int
	RatePerMinute  float64
	Burst          int
	Timeout        time.Duration
}

// toolError is a static message that is safe to show to the agent.
type toolError string

func (e toolError) Error() string { return string(e) }

const (
	errDenied      toolError = "permission denied: this account or action is not available"
	errRate        toolError = "rate limit reached; wait before calling again"
	errArgs        toolError = "invalid arguments"
	errRecipient   toolError = "a recipient is not allowed: drafts may be addressed only to the account's own address and addresses the user has allowlisted"
	errTimeout     toolError = "the request timed out"
	errConfig      toolError = "the configuration could not be read"
	errCredentials toolError = "the account credentials are not available"
	errMail        toolError = "the mail server request failed"
	errNotFound    toolError = "message not found"
	errNoDrafts    toolError = "no drafts mailbox was found on the server"
	errUnsure      toolError = "the draft could not be confirmed; check the drafts mailbox before trying again"
	errAudit       toolError = "the audit log could not be written"
	errAuditDraft  toolError = "the audit log could not be written; a draft may have been saved, check the drafts mailbox"
	errInternal    toolError = "internal error"
)

type access int

const (
	accessNone access = iota // no single account involved
	accessRead
	accessDraft
)

type param struct {
	name, kind, desc string // kind is "string" or "integer"
	required         bool
}

type request struct {
	strings map[string]string
	ints    map[string]int64
	grant   config.MCPGrant
}

type tool struct {
	name, desc string
	access     access
	params     []param
	run        func(*Server, context.Context, *request) (text string, count int, err error)
}

type Server struct {
	opts    Options
	limiter *rate.Limiter
}

// New returns an MCP server with the five tools and nothing else.
func New(opts Options) (*mcp.Server, error) {
	if opts.Audit == nil {
		return nil, errors.New("an audit log is required")
	}
	if opts.DefaultResults <= 0 {
		opts.DefaultResults = defaultResults
	}
	if opts.MaxResults <= 0 {
		opts.MaxResults = maxResults
	}
	if opts.RatePerMinute <= 0 {
		opts.RatePerMinute = ratePerMinute
	}
	if opts.Burst <= 0 {
		opts.Burst = rateBurst
	}
	if opts.Timeout <= 0 {
		opts.Timeout = callTimeout
	}
	s := &Server{opts: opts, limiter: rate.NewLimiter(rate.Limit(opts.RatePerMinute/60), opts.Burst)}

	// No logger is given to the SDK. Declaring only tools also turns off the
	// default logging capability.
	srv := mcp.NewServer(&mcp.Implementation{Name: "thundergopher", Version: "0.1.0"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}})
	for _, t := range tools {
		srv.AddTool(&mcp.Tool{Name: t.name, Description: t.desc, InputSchema: schema(t.params)}, s.handler(t))
	}
	return srv, nil
}

func schema(params []param) map[string]any {
	props := map[string]any{}
	required := []string{}
	for _, p := range params {
		props[p.name] = map[string]any{"type": p.kind, "description": p.desc}
		if p.required {
			required = append(required, p.name)
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

// handler is the single path of every tool call: rate limit, timeout, panic
// recovery, argument decoding, permission check, tool, audit.
func (s *Server) handler(t tool) mcp.ToolHandler {
	return func(ctx context.Context, call *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		account := "-"
		var text string
		var count int
		var acted bool

		err := func() (err error) {
			if !s.limiter.Allow() {
				return errRate
			}
			ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
			defer cancel()
			defer func() {
				if recover() != nil {
					err = errInternal
				}
			}()
			req, ok := decode(t.params, call.Params.Arguments)
			if !ok {
				return errArgs
			}
			if t.access != accessNone {
				grant, err := s.authorize(req.strings["account"], t.access)
				if err != nil {
					return err
				}
				req.grant, account = grant, grant.Label
			}
			if s.opts.Audit.Check() != nil {
				return errAudit
			}
			acted = true
			text, count, err = t.run(s, ctx, req)
			if err != nil && timedOut(ctx) && !errors.Is(err, errUnsure) {
				return errTimeout
			}
			return err
		}()

		if err != nil {
			count = 0
		}
		logErr := s.opts.Audit.Write(audit.Entry{
			Time: start.UTC(), Tool: t.name, Account: account, Count: count,
			OK: err == nil, DurationMS: time.Since(start).Milliseconds(),
		})
		switch {
		case logErr != nil && acted && t.access == accessDraft:
			err = errAuditDraft
		case logErr != nil:
			err = errAudit
		}
		if err != nil {
			// Only static messages reach the agent.
			var safe toolError
			if !errors.As(err, &safe) {
				safe = errMail
			}
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(safe)}}}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
	}
}

// timedOut also covers a connection deadline that fired just before the
// context noticed.
func timedOut(ctx context.Context) bool {
	d, ok := ctx.Deadline()
	return ctx.Err() != nil || (ok && !time.Now().Before(d))
}

// decode accepts exactly the declared arguments, with exact names and types.
func decode(params []param, raw json.RawMessage) (*request, bool) {
	fields := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, false
		}
	}
	req := &request{strings: map[string]string{}, ints: map[string]int64{}}
	seen := 0
	for _, p := range params {
		v, ok := fields[p.name]
		if !ok {
			if p.required {
				return nil, false
			}
			continue
		}
		seen++
		if string(v) == "null" {
			return nil, false
		}
		if p.kind == "integer" {
			var n int64
			if json.Unmarshal(v, &n) != nil {
				return nil, false
			}
			req.ints[p.name] = n
		} else {
			var str string
			if json.Unmarshal(v, &str) != nil {
				return nil, false
			}
			req.strings[p.name] = str
		}
	}
	return req, seen == len(fields)
}

// grants reloads the configuration, so revoking access takes effect at once.
func (s *Server) grants() ([]config.MCPGrant, bool, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, false, errConfig
	}
	readOnly := s.opts.ReadOnly || (cfg.MCP != nil && cfg.MCP.ReadOnly)
	return cfg.MCPGrants(), readOnly, nil
}

// authorize resolves a label or address. Every refusal is the same error, and
// it happens before any credential or network access.
func (s *Server) authorize(name string, need access) (config.MCPGrant, error) {
	// Normalize trims space, which would let a trailing line break through.
	if strings.ContainsFunc(name, hidden) {
		return config.MCPGrant{}, errArgs
	}
	grants, readOnly, err := s.grants()
	if err != nil {
		return config.MCPGrant{}, err
	}
	i := slices.IndexFunc(grants, func(g config.MCPGrant) bool { return strings.EqualFold(g.Label, name) })
	if i < 0 {
		i = slices.IndexFunc(grants, func(g config.MCPGrant) bool {
			return config.Normalize(g.Account.Email) == config.Normalize(name)
		})
	}
	if i < 0 || (need == accessDraft && (readOnly || !grants[i].Drafts)) {
		return config.MCPGrant{}, errDenied
	}
	return grants[i], nil
}
