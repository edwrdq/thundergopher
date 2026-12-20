// Command thundergopher-mcp is an MCP server over stdin and stdout that lets
// an AI agent read mail and create drafts for the accounts the user granted.
package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/edwrdq/thundergopher/cmd/thundergopher-mcp/internal/audit"
	"github.com/edwrdq/thundergopher/cmd/thundergopher-mcp/internal/server"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// fail writes a static message: nothing from arguments, config or mail.
func fail(msg string) int {
	io.WriteString(os.Stderr, "thundergopher-mcp: "+msg+"\n")
	return 1
}

func run(args []string) int {
	// go-imap logs through the standard logger, possibly with server data.
	log.SetOutput(io.Discard)

	flags := flag.NewFlagSet("thundergopher-mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	readOnly := flags.Bool("read-only", false, "do not allow drafts")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return fail("usage: thundergopher-mcp [-read-only]")
	}

	path, err := audit.DefaultPath()
	if err != nil {
		return fail("no user config directory")
	}
	auditLog, err := audit.Open(path)
	if err != nil {
		return fail("cannot open the audit log")
	}
	srv, err := server.New(server.Options{ReadOnly: *readOnly, Audit: auditLog})
	if err != nil {
		return fail("cannot start")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return fail("session ended with an error")
	}
	return 0
}
