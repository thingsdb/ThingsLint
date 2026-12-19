package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/thingsdb/ThingsLint/internal/lint"
	"github.com/thingsdb/ThingsLint/internal/schema"
)

type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	var files stringSlice
	var sources []schema.Source
	host := flag.String("host", "", "ThingsDB host (e.g. localhost:9200) for live query")
	scope := flag.String("scope", "//stuff", "ThingsDB scope")
	token := flag.String("token", "", "ThingsDB auth token")
	user := flag.String("user", "admin", "ThingsDB username (when not using -token)")
	password := flag.String("password", "", "ThingsDB password (when not using -token)")
	timeout := flag.Duration("timeout", 10*time.Second, "ThingsDB query timeout")
	live := flag.Bool("live", false, "also lint procedures, type methods, and enum methods from ThingsDB")
	save := flag.String("save", "", "write loaded/fetched interfaces to a .mp file")
	flag.Var(&files, "f", "path to interface .mp snapshot file (repeatable)")

	flag.Parse()

	if len(files) == 0 && *host == "" {
		fmt.Fprintln(os.Stderr, "tilint: provide at least one -f <file.mp> or -host <addr>")
		flag.Usage()
		os.Exit(2)
	}

	ifaces := &schema.Interfaces{}

	if len(files) > 0 {
		for _, path := range files {
			part, err := schema.LoadFile(path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "tilint: %v\n", err)
				os.Exit(1)
			}
			schema.Merge(ifaces, part)
		}
	} else {
		if *token == "" && *password == "" {
			fmt.Fprintln(os.Stderr, "tilint: provide -token or -password with -host")
			os.Exit(2)
		}
		var err error
		ifaces, err = schema.Fetch(schema.ConnConfig{
			Host:     *host,
			Scope:    *scope,
			Token:    *token,
			User:     *user,
			Password: *password,
			Timeout:  *timeout,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "tilint: %v\n", err)
			os.Exit(1)
		}
		if *save != "" {
			if err := schema.SaveFile(*save, ifaces); err != nil {
				fmt.Fprintf(os.Stderr, "tilint: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("saved interfaces to %s\n", *save)
		}
	}

	fmt.Printf("loaded ThingsDB %s (scope: %s)\n", ifaces.Version, ifaces.Scope)
	fmt.Printf("  types:      %d\n", len(ifaces.Types))
	fmt.Printf("  wpo_types:  %d\n", len(ifaces.WPOTypes))
	fmt.Printf("  enums:      %d\n", len(ifaces.Enums))
	fmt.Printf("  procedures: %d\n", len(ifaces.Procedures))
	if ifaces.Builtins != nil {
		fmt.Printf("  builtins:   %d types, %d functions\n",
			len(ifaces.Builtins.Types), len(ifaces.Builtins.Functions))
	}

	for _, path := range flag.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tilint: %v\n", err)
			os.Exit(1)
		}
		sources = append(sources, schema.Source{
			Name:   path,
			Code:   string(data),
			IsFile: true,
		})
	}

	if *live {
		if *host == "" {
			fmt.Fprintln(os.Stderr, "tilint: -live requires -host")
			os.Exit(2)
		}
		liveSources, err := schema.FetchSources(schema.ConnConfig{
			Host:     *host,
			Scope:    *scope,
			Token:    *token,
			User:     *user,
			Password: *password,
			Timeout:  *timeout,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "tilint: %v\n", err)
			os.Exit(1)
		}
		sources = append(sources, liveSources...)
	}

	diags := lint.CheckAll(ifaces, sources)
	for _, d := range diags {
		fmt.Printf("%s:%d:%d: %s\n", d.Source, d.Line, d.Col, d.Message)
	}
	if len(diags) > 0 {
		os.Exit(1)
	}
}
