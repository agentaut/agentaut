// Agentaut runs your coding agents in one terminal screen.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/agentaut/agentaut/internal/agent"
	"github.com/agentaut/agentaut/internal/claude"
	"github.com/agentaut/agentaut/internal/codex"
	"github.com/agentaut/agentaut/internal/host"
	"github.com/agentaut/agentaut/internal/opencode"
	"github.com/agentaut/agentaut/internal/session"
	"github.com/agentaut/agentaut/internal/ui"
)

// version is set when a release is built.
var version = "dev"

func main() {
	asJSON := flag.Bool("json", false, "print the sessions once as JSON and exit")
	demo := flag.Bool("demo", false, "show the screen with example sessions")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), "Agentaut runs your coding agents in one screen.\n\nUsage: agentaut [options]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "agentaut: unexpected argument %q\n", flag.Arg(0))
		os.Exit(2)
	}

	sources := []ui.Source{claude.New(), codex.New(version), opencode.New()}
	if *demo {
		sources = []ui.Source{ui.Demo{}}
	}
	var err error
	switch {
	case *showVersion:
		fmt.Println("agentaut", version)
	case *asJSON:
		err = printJSON(sources)
	default:
		var srv *host.Server
		var agents []agent.Agent
		if !*demo {
			agents = agent.Installed()
			if srv, err = host.New(); err != nil && !errors.Is(err, host.ErrNoTmux) {
				break
			}
		}
		err = ui.Run(sources, srv, agents)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agentaut:", err)
		os.Exit(1)
	}
}

// printJSON prints what could be read even when one tool fails.
func printJSON(sources []ui.Source) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	list := []session.Session{}
	var errs error
	for _, s := range sources {
		got, err := s.List(ctx)
		list, errs = append(list, got...), errors.Join(errs, err)
	}
	session.Sort(list)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return errors.Join(errs, enc.Encode(list))
}
