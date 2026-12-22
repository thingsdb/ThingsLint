package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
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

const (
	colorReset  = "\033[0m"
	colorDim    = "\033[2m"
	colorRed    = "\033[31m"
	colorYellow = "\033[33m"
	colorCyan   = "\033[36m"
)

func loadVarsFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}

	return out, nil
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
	varsPath := flag.String("vars", "", "path to JSON file with initial variable types")
	flag.Var(&files, "f", "path to interface .mp snapshot file (repeatable)")

	flag.Parse()

	if len(files) == 0 && *host == "" {
		fmt.Fprintln(os.Stderr, "tilint: provide at least one -f <file.mp> or -host <addr>")
		flag.Usage()
		os.Exit(2)
	}

	var initialVars map[string]any
	if *varsPath != "" {
		var err error
		initialVars, err = loadVarsFile(*varsPath)
		if err != nil {
			log.Fatalf("reading vars file: %v", err)
		}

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
			Vars:   initialVars,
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
	useColor := shouldUseColor()
	for _, d := range diags {
		fmt.Println(formatDiagnostic(d, useColor))
	}
	if len(diags) > 0 {
		printSummary(diags, useColor)
		os.Exit(1)
	}
}

func formatDiagnostic(d lint.Diagnostic, useColor bool) string {
	loc := fmt.Sprintf("%s:%d:%d", d.Source, d.Line, d.Col)
	if !useColor {
		if d.Code != "" {
			return fmt.Sprintf("%s: %s [%s]", loc, d.Message, d.Code)
		}
		return fmt.Sprintf("%s: %s", loc, d.Message)
	}

	if d.Code != "" {
		return fmt.Sprintf("%s%s:%s %s %s[%s]%s",
			colorCyan, loc, colorReset,
			d.Message,
			colorDim, d.Code, colorReset,
		)
	}
	return fmt.Sprintf("%s%s:%s %s", colorCyan, loc, colorReset, d.Message)
}

func shouldUseColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func printSummary(diags []lint.Diagnostic, useColor bool) {
	counts := make(map[string]int)
	for _, d := range diags {
		code := d.Code
		if code == "" {
			code = "other"
		}
		counts[code]++
	}

	codes := make([]string, 0, len(counts))
	for code := range counts {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool {
		if counts[codes[i]] != counts[codes[j]] {
			return counts[codes[i]] > counts[codes[j]]
		}
		return codes[i] < codes[j]
	})

	fmt.Println()
	if useColor {
		fmt.Printf("%sfound %d issue(s):%s\n", colorRed, len(diags), colorReset)
	} else {
		fmt.Printf("found %d issue(s):\n", len(diags))
	}
	for _, code := range codes {
		if useColor {
			fmt.Printf("  %s%-22s%s %d\n", colorDim, code, colorReset, counts[code])
		} else {
			fmt.Printf("  %-22s %d\n", code, counts[code])
		}
	}
}
